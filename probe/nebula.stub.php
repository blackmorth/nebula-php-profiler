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

/**
 * Adds $by to the counter $name of the profile in progress: emails sent, products loaded, calls to a service.
 * The agent shows the counters with the request and budgets can bound them (metrics[emails.sent]: <= 1).
 * Returns false, at once, when nothing is profiled, so the call can stay in production code; also false past
 * 64 different names in one profile.
 *
 * @throws ValueError when $name is empty or longer than 100 bytes, or $by is negative, profiled or not
 */
function nebula_count(string $name, int $by = 1): bool {}

/**
 * The headers that make a service this request calls profile its part too, its profile linked to this one:
 * X-Nebula-Profile (nebula.trigger_key, or 1) and X-Nebula-Parent (this profile's id). Empty when nothing is
 * profiled. Add them to calls to your own services only, never to third parties: they carry the trigger key.
 * integrations/http-client adds them for Guzzle and Symfony HttpClient.
 *
 * @return array<string, string>
 */
function nebula_propagation_headers(): array {}
