<?php
// Router of the php -S server of features-check.sh: answers the id of its own profile.
usleep(5000);
echo nebula_request_id() ?? 'none';
