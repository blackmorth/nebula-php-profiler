ARG PHP_VERSION=8.2-cli
FROM php:${PHP_VERSION}

ENV PROFILE_NAME=${PROFILE_NAME}

RUN apt-get update \
    && apt-get install -y --no-install-recommends autoconf g++ make \
    && rm -rf /var/lib/apt/lists/*

RUN mkdir -p /artifacts

WORKDIR /usr/src/nebula/probe
COPY probe/ ./

RUN phpize \
    && ./configure --enable-nebula \
    && make -j"$(nproc)"

CMD ["bash", "-lc", "cp modules/nebula.so /artifacts/nebula-${PROFILE_NAME}.so && ls -lh /artifacts"]
