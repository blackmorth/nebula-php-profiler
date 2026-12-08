<?php
function handle(): string
{
    usleep(20_000);
    return 'ok';
}
http_response_code(201);
echo handle();
