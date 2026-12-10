#!/bin/sh
set -e

# Trust the local mkcert CA inside the container so outgoing PHP/curl
# calls to other .test/.local domains (e.g. cross-project API calls)
# validate the same certificates the host browser already trusts.
if [ -f /certs/rootCA.pem ]; then
    if [ "$(id -u)" = 0 ]; then
        cp /certs/rootCA.pem /usr/local/share/ca-certificates/mkcert-rootCA.crt || true
        update-ca-certificates || true
    else
        # The containers run as the user: the system store belongs to root, so
        # the CA goes in a bundle of its own that OpenSSL, curl and PHP use
        bundle=/tmp/ca-certificates.crt
        if cat /etc/ssl/certs/ca-certificates.crt /certs/rootCA.pem > "$bundle"; then
            export SSL_CERT_FILE="$bundle" CURL_CA_BUNDLE="$bundle"
            mkdir -p /tmp/php-conf.d
            printf 'openssl.cafile=%s\ncurl.cainfo=%s\n' "$bundle" "$bundle" > /tmp/php-conf.d/mkcert.ini
            export PHP_INI_SCAN_DIR="$PHP_INI_DIR/conf.d:/tmp/php-conf.d"
        fi
    fi
fi

# The workers of the projects (PHP_WORKERS): FrankenManager mounts their
# supervisord configuration, which runs in the background as the user
workers=/etc/frankenmanager/workers/start.sh
if [ -f "$workers" ] && command -v supervisord >/dev/null 2>&1; then
    sh "$workers" || echo "frankenmanager: the workers did not start" >&2
fi

exec docker-php-entrypoint "$@"
