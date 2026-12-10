/* The JIT modes under which sampling is safe, see jit.h. */
#include "jit.h"

#include <ctype.h>
#include <stdlib.h>
#include <string.h>
#include <strings.h>

/* A buffer of 0 ("0", "0M", empty) leaves the JIT off whatever opcache.jit says. */
static bool buffer_empty(const char *size)
{
    return !size || strtoull(size, NULL, 10) == 0;
}

nebula_jit_mode nebula_jit_mode_of(const char *jit, const char *buffer_size)
{
    if (!jit || !jit[0] || buffer_empty(buffer_size)) {
        return NEBULA_JIT_OFF;
    }
    if (strcasecmp(jit, "disable") == 0 || strcasecmp(jit, "off") == 0 || strcmp(jit, "0") == 0) {
        return NEBULA_JIT_OFF;
    }
    if (strcasecmp(jit, "tracing") == 0 || strcasecmp(jit, "on") == 0) {
        return NEBULA_JIT_TRACING;
    }
    /* CRTO: CPU, Register allocation, Trigger, Optimisation level; trigger 5 is tracing. */
    if (strlen(jit) == 4 && isdigit((unsigned char)jit[0]) && isdigit((unsigned char)jit[1])
        && isdigit((unsigned char)jit[2]) && isdigit((unsigned char)jit[3])) {
        if (jit[3] == '0') {
            return NEBULA_JIT_OFF; /* optimisation level 0: no JIT */
        }
        return jit[2] == '5' ? NEBULA_JIT_TRACING : NEBULA_JIT_UNSAFE;
    }
    return NEBULA_JIT_UNSAFE;
}
