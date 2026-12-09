# Builds nebula.so for one PHP version against the official image, and exports only the file:
#   docker build -f probe/Dockerfile --build-arg PHP_VERSION=8.4 --output type=local,dest=dist probe
# PHP_VARIANT=zts builds for thread-safe PHP (FrankenPHP, Apache worker MPM), which loads only a ZTS build.
ARG PHP_VERSION=8.4
ARG PHP_VARIANT=cli
FROM php:${PHP_VERSION}-${PHP_VARIANT} AS build
WORKDIR /src
COPY . .
RUN phpize && ./configure --enable-nebula && make -j"$(nproc)" \
    && test "$(php -d extension=$PWD/modules/nebula.so -r 'echo phpversion("nebula");')" != ""

FROM scratch
ARG PHP_VERSION
COPY --from=build /src/modules/nebula.so /nebula.so
