<?php
// Minimal FastCGI client: php fcgi.php HOST:PORT SCRIPT [HEADER_VALUE]. Prints the response body.

[, $address, $script] = $argv;
$header = $argv[3] ?? null;

function record(int $type, string $content): string
{
    return pack('CCnnCx', 1, $type, 1, strlen($content), 0) . $content;
}

function pair(string $name, string $value): string
{
    $length = fn (string $s): string => strlen($s) < 128 ? chr(strlen($s)) : pack('N', strlen($s) | 0x80000000);
    return $length($name) . $length($value) . $name . $value;
}

$params = [
    'SCRIPT_FILENAME' => $script,
    'SCRIPT_NAME' => '/' . basename($script),
    // A front controller: the URI the client asked for is not the script name.
    'REQUEST_URI' => '/shop/items?from=fcgi',
    'QUERY_STRING' => 'from=fcgi',
    'REQUEST_METHOD' => 'GET',
    'SERVER_PROTOCOL' => 'HTTP/1.1',
    'GATEWAY_INTERFACE' => 'CGI/1.1',
];
if ($header !== null) {
    $params['HTTP_X_NEBULA_PROFILE'] = $header;
}
$body = '';
foreach ($params as $name => $value) {
    $body .= pair($name, $value);
}

$socket = stream_socket_client('tcp://' . $address, $errno, $error, 5) or exit("connect: $error\n");
fwrite($socket, record(1, pack('nCx5', 1, 0)) . record(4, $body) . record(4, '') . record(5, ''));

$stdout = '';
while (!feof($socket)) {
    $head = fread($socket, 8);
    if (strlen($head) < 8) {
        break;
    }
    $h = unpack('Cversion/Ctype/nid/nlength/Cpadding', $head);
    $content = $h['length'] > 0 ? stream_get_contents($socket, $h['length']) : '';
    if ($h['padding'] > 0) {
        fread($socket, $h['padding']);
    }
    if ($h['type'] === 6) {
        $stdout .= $content;
    }
    if ($h['type'] === 3) {
        break;
    }
}
echo substr($stdout, strpos($stdout, "\r\n\r\n") + 4);
