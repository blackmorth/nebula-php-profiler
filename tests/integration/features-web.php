<?php
// Router of the php -S server of features-check.sh: answers the id of its own profile, counts one page.
usleep(5000);
nebula_count('pages.rendered');
echo nebula_request_id() ?? 'none';
