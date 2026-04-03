<?php

function a() { b(); }
function b() { usleep(10000); }

for ($i = 0; $i < 1000; $i++) {
    a();
}

echo "OK\n";