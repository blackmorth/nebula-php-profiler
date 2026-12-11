<?php
// Two pages for the budgets of budgets.yaml: one within them, one over.
if ($_SERVER['REQUEST_URI'] === '/slow') {
    usleep(30000);
}
echo 'ok';
