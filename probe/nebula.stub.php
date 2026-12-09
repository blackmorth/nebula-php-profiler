<?php

/**
 * Declarations of the functions of the nebula extension, for IDEs and static analysis; not loaded by PHP.
 */

/**
 * Ends the profile in progress, if any, and starts one named $label when this unit of work is to be
 * profiled: NEBULA_PROFILE is set, the trigger header was sent, or the nebula.sample_rate draw says so.
 * Meant for workers and other long-running scripts, to make one profile per job.
 *
 * @return bool whether the job is profiled
 */
function nebula_start(string $label): bool {}

/**
 * Ends the profile in progress, if any.
 */
function nebula_stop(): void {}

/**
 * The id of the profile in progress, as the agent's interface and API name it, or null when nothing is profiled.
 * A profiled web request also sends it in the X-Nebula-Request response header.
 */
function nebula_request_id(): ?string {}
