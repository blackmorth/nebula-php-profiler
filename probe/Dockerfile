ARG PHP_VERSION=8.2-cli
FROM php:${PHP_VERSION}

RUN apt-get update \
    && apt-get install -y --no-install-recommends autoconf g++ make \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /usr/src/nebula/probe
COPY probe/ ./

RUN phpize \
    && ./configure --enable-nebula \
    && make -j"$(nproc)"

CMD ["bash", "-lc", "mkdir -p /artifacts && cp modules/nebula.so /artifacts/nebula-${PHP_VERSION}.so && ls -lh /artifacts"]
