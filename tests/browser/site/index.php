<?php
function work() { $s = 0; for ($i = 0; $i < 300000; $i++) { $s += $i % 7; } return $s; }
header('Content-Type: text/html');
echo "<!doctype html><title>e2e</title><p id=r>", work(), "</p>";
echo "<script>fetch('/api.php').then(r => r.text()).then(t => document.body.dataset.api = t)</script>";
