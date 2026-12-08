# Builds nebula.so for one PHP version against the official image, and exports only the file:
#   docker build -f probe/Dockerfile --build-arg PHP_VERSION=8.4 --output type=local,dest=dist probe
ARG PHP_VERSION=8.4
FROM php:${PHP_VERSION}-cli AS build
WORKDIR /src
COPY . .
RUN phpize && ./configure --enable-nebula && make -j"$(nproc)" \
    && test "$(php -d extension=$PWD/modules/nebula.so -r 'echo phpversion("nebula");')" != ""

FROM scratch
ARG PHP_VERSION
COPY --from=build /src/modules/nebula.so /nebula.so
