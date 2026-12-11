#ifndef NEBULA_ERROR_HOOKS_H
#define NEBULA_ERROR_HOOKS_H

/*
 * The PHP errors and exceptions of a profiled unit: PHP's error observer sees every error, before any error
 * handler of the application (Symfony's, Laravel's) and whatever error_reporting says, and the exception hook
 * every throw, caught or not. They are gathered by site in errors.c and sent at the end of the unit (message 10,
 * docs/protocol.md), their call stacks with the events' frames (io.c). Outside a profiled unit they cost a test.
 */
void nebula_error_hooks_minit(void);
void nebula_error_hooks_mshutdown(void);
void nebula_error_hooks_request_start(void);
/* Sends the unit's errors, after nebula_io_request_end() has sent the frames they refer to. */
void nebula_error_hooks_request_end(void);

#endif
