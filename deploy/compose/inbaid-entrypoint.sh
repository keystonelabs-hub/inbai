#!/bin/sh
set -eu

# Build the database URL here so the password is percent-encoded. Every byte
# outside the RFC 3986 unreserved set becomes %XX. The C locale makes the
# shell walk the password one byte at a time.
urlencode() {
	LC_ALL=C
	rest=$1
	out=
	while [ -n "$rest" ]; do
		tail=${rest#?}
		c=${rest%"$tail"}
		case $c in
		[A-Za-z0-9._~-]) out=$out$c ;;
		*) out=$out$(printf '%%%02X' $(($(printf '%d' "'$c") & 255))) ;;
		esac
		rest=$tail
	done
	printf '%s' "$out"
}

INBAI_DATABASE_URL="postgres://stalwart:$(urlencode "${PG_PASSWORD:?set PG_PASSWORD}")@postgres:5432/inbai?sslmode=disable"
export INBAI_DATABASE_URL
unset PG_PASSWORD

config=/config/config.json
echo "waiting for ${config}"
while [ ! -f "$config" ]; do
	sleep 2
done

# Compose can start the container as another user (user:). Then that user must
# be able to read the config, and there is nothing to change to.
if [ "$(id -u)" -ne 0 ]; then
	exec /usr/local/bin/inbaid serve --config "$config" --addr 0.0.0.0:8787
fi

# Give the inbaid user its own copy of the config, because the file on the host
# is readable only for its owner. Every start copies it again. compose.yaml
# keeps /run/inbaid in memory.
mkdir -p /run/inbaid
chmod 0711 /run/inbaid
rm -f /run/inbaid/config.json
install -m 0400 -o inbaid -g inbaid "$config" /run/inbaid/config.json

exec setpriv --reuid=inbaid --regid=inbaid --clear-groups --inh-caps=-all --no-new-privs \
	/usr/local/bin/inbaid serve --config /run/inbaid/config.json --addr 0.0.0.0:8787
