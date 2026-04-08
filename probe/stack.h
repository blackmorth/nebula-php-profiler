#ifndef NEBULA_STACK_H
#define NEBULA_STACK_H

#include <stdint.h>
#include "Zend/zend_execute.h"

uint64_t nebula_stack_hash(zend_execute_data *ex);

/*
 * nebula_stack_trace — sérialise la callstack dans buf.
 * Retourne le nombre d'octets écrits (hors NUL).
 * out_depth reçoit la profondeur réelle de la stack (avant troncature à 64).
 * Les frames C internes (ZEND_INTERNAL_FUNCTION) sont annotées avec le
 * suffixe "[c]" pour les distinguer du userland PHP dans l'UI.
 */
int nebula_stack_trace(zend_execute_data *ex, char *buf, uint32_t buf_size,
                       uint16_t *out_depth);

#endif
