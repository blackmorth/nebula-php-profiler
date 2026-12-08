#ifndef NEBULA_STACK_H
#define NEBULA_STACK_H

#include "php.h"
#include <stdbool.h>

/* Deeper stacks keep their leaf-most frames, under a "[truncated]" root. */
#define NEBULA_MAX_FRAMES 128
#define NEBULA_MAX_FRAME_NAME 255

/* Writes the display name of a function ("Class::method", "{closure}", "include app.php"...). */
size_t nebula_frame_name(zend_execute_data *ex, bool outermost, char *out, size_t cap);

/* True for the frame of the script PHP started with, shown as {main}. */
bool nebula_is_outermost(zend_execute_data *ex);

/* Records the current call stack with the given weight and sends it to the agent. */
bool nebula_send_sample(zend_execute_data *ex, uint32_t weight);

#endif
