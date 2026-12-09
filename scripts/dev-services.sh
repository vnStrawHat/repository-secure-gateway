#!/usr/bin/env bash
# Dev services (Postgres, S3/SeaweedFS, LDAP, OIDC/SAML IdP) as containers (wslc, or docker where
# there is no wslc). Images come through $RSG_REGISTRY when it is set. Data lives in .tmp/dev-services/.
#   scripts/dev-services.sh up | wait | down | status | reset
set -euo pipefail
. "$(dirname "$0")/lib/env.sh"
export MSYS_NO_PATHCONV=1   # keep container paths like /data unchanged

data="$TMP/dev-services"
services=(rsg-postgres rsg-s3 rsg-ldap rsg-idp)

host_dir() { mkdir -p "$data/$1"; cygpath -w "$data/$1" 2>/dev/null || echo "$data/$1"; }
ctr="$RSG_CONTAINER"
reg="${RSG_REGISTRY:+$RSG_REGISTRY/}"
exists()   { "$ctr" container list --all 2>/dev/null | grep -qw "$1"; }

run_service() {
  case "$1" in
    rsg-postgres)
      "$ctr" container run -d --name rsg-postgres -p 15432:5432 \
        -e POSTGRES_USER=rsg -e POSTGRES_PASSWORD=rsg -e POSTGRES_DB=rsg \
        -e PGDATA=/var/lib/postgresql/data/pgdata \
        -v "$(host_dir postgres):/var/lib/postgresql/data" \
        "${reg}library/postgres:18-alpine" ;;
    rsg-s3)
      "$ctr" container run -d --name rsg-s3 -p 18333:8333 \
        -e AWS_ACCESS_KEY_ID="$RSG_TEST_S3_ACCESS_KEY" -e AWS_SECRET_ACCESS_KEY="$RSG_TEST_S3_SECRET_KEY" \
        -v "$(host_dir seaweedfs):/data" \
        "${reg}chrislusf/seaweedfs:latest" server -dir=/data -s3 ;;
    rsg-ldap) # test directory, seeded from scripts/ldap-seed.ldif; data is not kept on reset
      "$ctr" container run -d --name rsg-ldap -p 127.0.0.1:13389:389 \
        -e LDAP_ORGANISATION=RSG -e LDAP_DOMAIN=example.org -e LDAP_ADMIN_PASSWORD="$RSG_TEST_LDAP_PASSWORD" \
        "${reg}osixia/openldap:1.5.0"
      for _ in $(seq 30); do
        "$ctr" container exec -i rsg-ldap ldapadd -x -H ldap://localhost -D "$RSG_TEST_LDAP_BIND_DN" -w "$RSG_TEST_LDAP_PASSWORD" \
          < "$(dirname "$0")/ldap-seed.ldif" >/dev/null 2>&1 && break
        sleep 1
      done ;;
    rsg-idp) # test identity provider (OIDC and SAML), realm from scripts/idp-realm.json
      host_dir idp >/dev/null; cp "$(dirname "$0")/idp-realm.json" "$data/idp/"
      "$ctr" container run -d --name rsg-idp -p 127.0.0.1:18081:8081         -e KC_BOOTSTRAP_ADMIN_USERNAME=admin -e KC_BOOTSTRAP_ADMIN_PASSWORD="$RSG_TEST_IDP_ADMIN_PASSWORD"         -v "$(host_dir idp):/opt/keycloak/data/import"         "${RSG_REGISTRY:-quay.io}/keycloak/keycloak:26.0" start-dev --http-port 8081 --import-realm ;;
  esac
}

case "${1:-up}" in
  up)
    for s in "${services[@]}"; do
      if exists "$s"; then "$ctr" container start "$s" >/dev/null; else run_service "$s" >/dev/null; fi
    done
    "$ctr" container list --all
    echo "Postgres: $RSG_TEST_PG_DSN"
    echo "S3:       $RSG_TEST_S3_ENDPOINT ($RSG_TEST_S3_ACCESS_KEY / $RSG_TEST_S3_SECRET_KEY)"
    echo "LDAP:     $RSG_TEST_LDAP_URL ($RSG_TEST_LDAP_BIND_DN)"
    echo "IdP:      $RSG_TEST_IDP_URL (realm rsg; starts in about a minute)" ;;
  wait)   # until Postgres, S3 and the IdP answer (LDAP is seeded by "up"); at most 5 minutes
    for _ in $(seq 150); do
      "$ctr" container exec rsg-postgres pg_isready -q -U rsg >/dev/null 2>&1 &&
        curl -s "$RSG_TEST_S3_ENDPOINT" >/dev/null &&
        curl -sf "$RSG_TEST_IDP_URL" >/dev/null && { echo "dev services: ready"; exit 0; }
      sleep 2
    done
    echo "dev services: not ready after 5 minutes" >&2; exit 1 ;;
  down)   for s in "${services[@]}"; do "$ctr" container stop "$s" >/dev/null 2>&1 || true; done; "$ctr" container list --all ;;
  status) "$ctr" container list --all ;;
  reset)  for s in "${services[@]}"; do "$ctr" container remove -f "$s" >/dev/null 2>&1 || true; done
          rm -rf "$data"; echo "Removed dev containers and data." ;;
  *)      echo "usage: dev-services.sh up|wait|down|status|reset" >&2; exit 2 ;;
esac
