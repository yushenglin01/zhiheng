# Included by operator commands after changing to the installation directory.
set -eu
umask 077

fail() {
    printf '%s\n' "$1" >&2
    exit 1
}

check_arch() {
    command -v docker >/dev/null || fail 'Docker Engine is required'
    server=$(docker info --format '{{.OSType}}/{{.Architecture}}')
    case "$server" in
        linux/x86_64|linux/amd64) ;;
        *) [ "${ZH_QA_EMULATE_AMD64:-}" = 1 ] || fail "Requires Linux amd64. Current Docker server: $server"
            echo "QA only: amd64 emulation on $server" >&2 ;;
    esac
}

check_images() {
    [ -f images.lock ] || return 0
    check_arch
    count=0
    while read -r tag id; do
        image=$(docker image inspect --format '{{.Os}}/{{.Architecture}} {{.Id}}' "$tag") || fail "Run scripts/load.sh to install $tag first"
        [ "$image" = "linux/amd64 $id" ] || fail "Wrong architecture or image ID for $tag"
        count=$((count+1))
    done <images.lock
    [ "$count" = 3 ] || fail 'Invalid image manifest'
}

require_install() {
    [ -s .env ] && [ -s secrets/services.json ] || fail 'Run scripts/init.sh production first'
    command -v docker >/dev/null || fail 'Docker and Docker Compose v2 are required'
    docker compose version >/dev/null
    # Keep the scope and key used by backup/restore identical to Compose's configuration.
    [ -z "${COMPOSE_FILE:-}${COMPOSE_PROJECT_NAME:-}${ZH_MODE:-}${ZH_NETWORK_MODE:-}${ZH_SECRET:-}${ZH_BIND:-}${ZH_DB_PASSWORD:-}${ZH_DB_ROOT_PASSWORD:-}${ZH_PUBLIC_URL:-}${ZH_PORT:-}${ZH_BACK_PREFIX:-}${ZH_ADMIN_PASSWORD:-}${COMPOSE_ENV_FILES:-}" ] || fail 'Unset exported ZH_* / COMPOSE_* deployment variables and edit this installation’s .env instead.'
    case "$(setting ZH_MODE)" in
        demo) [ "$(setting ZH_BIND)" = 127.0.0.1 ] || fail 'The demo may only bind to 127.0.0.1' ;;
        production) ;;
        *) fail 'Unknown mode';;
    esac
    case "$(setting ZH_NETWORK_MODE)" in
        ""|intranet) ;;
        public)
            [ "$(setting ZH_MODE)" = production ] || fail 'Public access requires production mode'
            [ "$(setting ZH_BIND)" = 127.0.0.1 ] || fail 'Bind the application to 127.0.0.1 behind the HTTPS proxy'
            case "$(setting ZH_PUBLIC_URL)" in https://*) ;; *) fail 'Public access requires an HTTPS origin' ;; esac
            ;;
        *) fail 'ZH_NETWORK_MODE must be intranet or public' ;;
    esac
    docker compose config --quiet
    check_images
    if [ -f images.lock ]; then
        [ "$(docker compose config --images | sort)" = "$(cut -d' ' -f1 images.lock | sort)" ] || fail 'Compose uses a different set of images than the release'
    fi
}

setting() {
    awk -F= -v k="$1" '$1 == k {print substr($0, length(k)+2)}' .env
}

sha256_file() {
    if command -v sha256sum >/dev/null; then sha256sum "$@"
    else shasum -a 256 "$@"
    fi
}

key_id() {
    # ZH_SECRET is random hexadecimal material. Never store the actual key in a DB backup.
    setting ZH_SECRET | sha256_file | awk '{print $1}'
}

# Only the deployment principal can allocate schemas. No database-wide CREATE
# permission or privileged connection string is granted to the application.
prepare_workspace_store() {
    docker compose exec -T db psql -X -q -U bootstrap -d zhiheng -v ON_ERROR_STOP=1 <<'SQL'
DO $provision$
DECLARE schema_key text;
BEGIN
 FOR slot IN 1..8 LOOP
   schema_key := 'zh_space_' || slot;
   IF NOT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname=schema_key) THEN
     EXECUTE format('CREATE SCHEMA %I AUTHORIZATION zhiheng',schema_key);
     EXECUTE format('COMMENT ON SCHEMA %I IS %L',schema_key,'zhiheng workspace slot');
   END IF;
 END LOOP;
END $provision$;
SQL
}

check_ready() {
    n=0
    until docker compose exec -T app /platform health ready >/dev/null 2>&1; do
        n=$((n+1))
        [ "$n" -lt 90 ] || fail 'Startup did not finish. Inspect docker compose logs --tail 50 app rill.'
        sleep 2
    done
}
