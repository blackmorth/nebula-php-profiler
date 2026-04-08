#ifndef NEBULA_RINGBUF_H
#define NEBULA_RINGBUF_H

#include <stdint.h>
#include <stdatomic.h>

#define NEBULA_CAPACITY   65536
#define NEBULA_STACK_SIZE 512
#define NEBULA_URI_SIZE   128

/*
 * nebula_event_t — un sample capturé à un instant t.
 *
 * Champs nouveaux par rapport à la v0 :
 *   request_id   : identifiant unique de la requête PHP (RINIT → RSHUTDOWN).
 *                  Permet à l'agent de séparer les requêtes entrelacées dans
 *                  le ring et de calculer des métriques par-requête.
 *   cpu_ns       : temps CPU consommé par le thread PHP depuis le début de la
 *                  requête (CLOCK_THREAD_CPUTIME_ID). Permet de distinguer
 *                  les frames CPU-bound des frames I/O-bound (wall >> cpu).
 *   memory_bytes : mémoire PHP allouée au moment du sample (zend_memory_usage).
 *                  Corrèle consommation mémoire et callstack.
 *   stack_depth  : profondeur réelle de la callstack (avant troncature).
 *                  Permet de détecter les récursions profondes même si la
 *                  stack string est tronquée.
 *   uri          : REQUEST_URI ou script filename pour les CLI.
 *                  Permet à l'agent de ségréger les profils par endpoint.
 *   truncated    : 1 si la stack string a été coupée à NEBULA_STACK_SIZE.
 *
 * Taille totale : voir EventSize dans event.go — doit rester synchronisé.
 * Alignement    : chaque champ est aligné sur sa taille naturelle.
 *                 Padding explicite en fin pour aligner la struct à 8 octets.
 */
typedef struct {
    /* ── timing ── */
    uint64_t ts;           /* wall-clock MONOTONIC (ns) depuis boot         */
    uint64_t cpu_ns;       /* CPU time THREAD_CPUTIME_ID (ns) depuis RINIT  */

    /* ── identification ── */
    uint64_t stack_hash;   /* FNV-1a sur les noms de fonctions               */
    uint64_t request_id;   /* compteur atomique incrémenté à chaque RINIT    */

    /* ── ressources au moment du sample ── */
    uint64_t memory_bytes; /* zend_memory_usage(0) — mémoire allouée (bytes) */

    /* ── stack ── */
    uint16_t stack_depth;  /* profondeur réelle (avant troncature à 64)      */
    uint8_t  truncated;    /* 1 si stack string tronquée                     */
    uint8_t  _pad[5];      /* padding pour aligner uri à 8 octets            */

    char     uri[NEBULA_URI_SIZE];   /* REQUEST_URI ou script path (NUL-term) */
    char     stack[NEBULA_STACK_SIZE]; /* callstack plate "f1->f2->f3"        */
} nebula_event_t;

/*
 * nebula_ring_t — ring buffer lock-free en mémoire partagée.
 *
 * Layout du header (3 × uint64_t atomiques) :
 *   offset  0 : write_pos  — prochaine position à réserver (écrivains)
 *   offset  8 : commit_pos — prochaine position lisible (lecture safe)
 *   offset 16 : read_pos   — prochaine position à consommer (agent Go)
 *   offset 24 : dropped    — compteur d'events droppés (ring plein)
 */
typedef struct {
    atomic_uint_least64_t write_pos;
    atomic_uint_least64_t commit_pos;
    atomic_uint_least64_t read_pos;
    atomic_uint_least64_t dropped;    /* nouveau : compteur de drops          */
    nebula_event_t buffer[NEBULA_CAPACITY];
} nebula_ring_t;

extern nebula_ring_t *nebula_ring;

int nebula_ring_init(void);
int nebula_ring_push(nebula_event_t ev);

#endif
