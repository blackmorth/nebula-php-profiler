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

/*
 * Records the current call stack with the given weight in the batch of samples to send; false when it was
 * dropped. The caller counts it as sent, then calls nebula_samples_flush_if_due().
 */
bool nebula_send_sample(zend_execute_data *ex, uint32_t weight);
/* Sends the batch when full or old enough. */
void nebula_samples_flush_if_due(void);
/* Sends the batch now, waiting a little for room at the end of a profile; samples that do not leave move from
 * sent to dropped. */
void nebula_samples_flush(bool wait_for_room);
/* Forgets the batch (a forked child does not send its parent's samples). */
void nebula_samples_discard(void);

#endif
