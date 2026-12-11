<?php
// The called service: says which Nebula headers it got and whether it was profiled.
header('Content-Type: application/json');
echo json_encode([
    'path' => parse_url($_SERVER['REQUEST_URI'], PHP_URL_PATH),
    'parent' => $_SERVER['HTTP_X_NEBULA_PARENT'] ?? null,
    'profile' => $_SERVER['HTTP_X_NEBULA_PROFILE'] ?? null,
    'id' => nebula_request_id(),
]);
