#ifndef NEBULA_TRANSPORT_H
#define NEBULA_TRANSPORT_H

#include <stdint.h>
#include <stddef.h> /* pour size_t */
#include "ringbuf.h"  /* pour nebula_event_t */

/*
 * Transport UDP-like via Unix Domain Socket (SOCK_DGRAM).
 *
 * Pourquoi SOCK_DGRAM sur UDS plutôt que shm pré-alloué :
 *   - Zéro allocation permanente (pas de /dev/shm de 350MB)
 *   - Non-bloquant nativement : sendto() retourne EAGAIN si le
 *     buffer kernel est plein — PHP n'attend jamais l'agent
 *   - Multi-writer safe sans CAS : chaque worker a son propre fd,
 *     le kernel sérialise les datagrams
 *   - Les datagrams UDS sont atomiques jusqu'à ~212KB (Linux),
 *     un event de ~700 bytes passe en une seule écriture garantie
 *
 * Le shm reste optionnel pour les cas où on veut le zero-copy
 * (configurable via nebula.transport=shm|uds dans nebula.ini).
 */

#define NEBULA_SOCK_PATH "/run/nebula/nebula.sock"
#define NEBULA_SOCK_PATH_ENV "NEBULA_SOCK_PATH"

/* fd du socket UDP-like, -1 si non initialisé */
extern int nebula_uds_fd;

int  nebula_transport_init(void);
void nebula_transport_close(void);

/*
 * nebula_transport_send — envoie un event vers l'agent.
 * Non-bloquant : retourne 0 si droppé (agent absent ou buffer plein),
 * 1 si envoyé, -1 si erreur fatale.
 */
int nebula_transport_send(const nebula_event_t *ev);
int nebula_transport_send_callstats(const void *data, size_t len);
/* Compteur de drops exposé à l'agent via /proc ou via un second
 * datagram de type NEBULA_MSG_STATS envoyé à RSHUTDOWN */
extern uint64_t nebula_transport_drops;

/* Types de messages dans le datagram */
#define NEBULA_MSG_SAMPLE    0x01  /* nebula_event_t normal          */
#define NEBULA_MSG_CALLSTATS 0x02  /* flush des call stats (RSHUTDOWN) */
#define NEBULA_MSG_RESET     0x03  /* demande de reset agrégat        */

/*
 * nebula_datagram_t — enveloppe autour des messages.
 * Préfixe de 4 bytes pour que l'agent sache quoi désérialiser.
 */
typedef struct {
    uint8_t  msg_type;   /* NEBULA_MSG_* */
    uint8_t  version;    /* version du protocole, actuellement 1 */
    uint16_t payload_len;/* taille du payload qui suit           */
    /* payload suit immédiatement en mémoire */
} nebula_datagram_header_t;

#endif
