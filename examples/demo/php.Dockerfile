# PHP-FPM with the probe compiled from the repository sources.
FROM php:8.4-fpm
COPY probe/ /usr/src/nebula/
RUN cd /usr/src/nebula && phpize && ./configure --enable-nebula && make -j"$(nproc)" && make install \
    && cp nebula.ini "$PHP_INI_DIR/conf.d/nebula.ini" \
    && sed -i 's/^nebula.call_stats=0/nebula.call_stats=1/' "$PHP_INI_DIR/conf.d/nebula.ini"
