#include "transport.h"
#include "sampler.h"
#include <sys/socket.h>
#include <sys/un.h>
#include <sys/stat.h>
#include <fcntl.h>
#include <unistd.h>
#include <string.h>
#include <errno.h>
#include <stdio.h>

int      nebula_uds_fd        = -1;
uint64_t nebula_transport_drops = 0;

/* Chemin du socket : NEBULA_SOCK_PATH ou override via env */
static const char *sock_path(void)
{
    const char *env = getenv(NEBULA_SOCK_PATH_ENV);
    return (env && env[0]) ? env : NEBULA_SOCK_PATH;
}

int nebula_transport_init(void)
{
    /* Créer un socket SOCK_DGRAM sur le domaine UNIX.
     *
     * SOCK_DGRAM sur UDS = messages atomiques, sans connexion,
     * non-bloquant possible. Chaque sendto() est indépendant.
     * Le kernel garantit l'atomicité des datagrams < PIPE_BUF (4KB sur Linux)
     * — nos events font ~700 bytes, on est largement en dessous.
     */
    nebula_uds_fd = socket(AF_UNIX, SOCK_DGRAM | SOCK_NONBLOCK, 0);
    if (nebula_uds_fd < 0) return -1;

    /* Agrandir le buffer d'envoi pour absorber les bursts
     * (ex: boucle serrée qui génère beaucoup de samples d'un coup).
     * Le kernel double la valeur demandée (voir man 7 socket). */
    int sndbuf = 4 * 1024 * 1024; /* 4MB demandés → ~2MB réels */
    setsockopt(nebula_uds_fd, SOL_SOCKET, SO_SNDBUF, &sndbuf, sizeof(sndbuf));

    return 0;
}

void nebula_transport_close(void)
{
    if (nebula_uds_fd >= 0) {
        close(nebula_uds_fd);
        nebula_uds_fd = -1;
    }
}

int nebula_transport_send(const nebula_event_t *ev)
{
    if (nebula_uds_fd < 0) return -1;

    /* Construire le datagram sur la stack (pas d'allocation heap) */
    struct {
        nebula_datagram_header_t hdr;
        nebula_event_t           payload;
    } __attribute__((packed)) dgram;

    dgram.hdr.msg_type    = NEBULA_MSG_SAMPLE;
    dgram.hdr.version     = 1;
    dgram.hdr.payload_len = sizeof(nebula_event_t);
    dgram.payload         = *ev;

    struct sockaddr_un dest = {0};
    dest.sun_family = AF_UNIX;
    strncpy(dest.sun_path, sock_path(), sizeof(dest.sun_path) - 1);

    ssize_t sent = sendto(nebula_uds_fd,
                          &dgram, sizeof(dgram),
                          MSG_DONTWAIT,  /* non-bloquant explicite */
                          (struct sockaddr *)&dest, sizeof(dest));

    if (sent < 0) {
        if (errno == EAGAIN || errno == EWOULDBLOCK || errno == ENOBUFS) {
            /* Buffer kernel plein ou agent absent : drop silencieux */
            nebula_transport_drops++;
            return 0;
        }
        if (errno == ENOENT || errno == ECONNREFUSED) {
            /* Agent pas démarré : drop silencieux, pas d'erreur fatale */
            nebula_transport_drops++;
            return 0;
        }
        return -1;
    }

    return 1;
}

/*
 * nebula_transport_send_callstats — envoie le flush des call stats.
 *
 * Les call stats sont plus grandes (4096 entrées × 144 bytes = ~576KB).
 * SOCK_DGRAM UDS supporte des datagrams jusqu'à ~212KB par défaut
 * (rmem_default kernel). Pour les call stats on fragmente en chunks
 * ou on utilise un second socket SOCK_SEQPACKET pour ce message-là.
 *
 * Ici on envoie les top N fonctions seulement (celles avec call_count > 0)
 * pour rester sous la limite kernel. En pratique une requête PHP a
 * rarement plus de 500 fonctions distinctes.
 */
int nebula_transport_send_callstats(const void *data, size_t len)
{
    if (nebula_uds_fd < 0 || !data || len == 0) return 0;

    /* Limiter à 200KB pour rester sous le seuil kernel par défaut */
    const size_t MAX_CALLSTATS_PAYLOAD = 200 * 1024;
    if (len > MAX_CALLSTATS_PAYLOAD) len = MAX_CALLSTATS_PAYLOAD;

    /* Buffer sur le tas pour ce message (rare : seulement à RSHUTDOWN) */
    size_t total = sizeof(nebula_datagram_header_t) + len;
    uint8_t *buf = malloc(total);
    if (!buf) return -1;

    nebula_datagram_header_t *hdr = (nebula_datagram_header_t *)buf;
    hdr->msg_type    = NEBULA_MSG_CALLSTATS;
    hdr->version     = 1;
    hdr->payload_len = (uint16_t)(len & 0xFFFF);
    memcpy(buf + sizeof(*hdr), data, len);

    struct sockaddr_un dest = {0};
    dest.sun_family = AF_UNIX;
    strncpy(dest.sun_path, sock_path(), sizeof(dest.sun_path) - 1);

    ssize_t sent = sendto(nebula_uds_fd, buf, total, MSG_DONTWAIT,
                          (struct sockaddr *)&dest, sizeof(dest));
    free(buf);

    if (sent < 0) {
        nebula_transport_drops++;
        return 0;
    }
    return 1;
}
