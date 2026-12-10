# Install and operate

For whoever runs Repository Secure Gateway (`rsg`) from a release. A release holds the binaries, the container image as a tar, the Helm chart, `docker-compose.yml`, `rsg.example.yaml`, this guide, `RELEASE_NOTES.md`, `CHANGELOG.md`, the licences (`LICENSE`, `NOTICE`, `THIRD_PARTY_NOTICES.txt`; in the image under `/licenses`) and `SHA256SUMS`; check the files with `sha256sum -c SHA256SUMS`.

## Requirements

| What | Notes |
|---|---|
| PostgreSQL | An empty database and a user that owns it (a migration creates the `pg_trgm` extension). Developed and tested on PostgreSQL 18 |
| A data directory | Temporary files, uploads in progress and the default blob store (`<data_dir>/blobs`). Size it for what the repositories will hold, unless they use S3 |
| A secret key | 32 random bytes in base64 (`head -c 32 /dev/urandom \| base64`). It encrypts the secrets kept in the database: keep it, and keep it the same on every replica |
| The image scanner | Only for scanning Docker images. The container image brings it; beside the plain binary, put `trivy` on `PATH` or name it in `scanner.trivy` |

Everything else (repositories, blob stores, sign-in sources, policies) is configured in the web UI or through the API after the first start.

## Run with Docker Compose

For a first look, or one small host. `docker-compose.yml` starts the gateway's image, pulled from `ghcr.io`, and a PostgreSQL only the gateway reaches; the data of both is kept in two named volumes.

```
echo "RSG_SECRET_KEY=$(head -c 32 /dev/urandom | base64)" > .env
docker compose up -d
docker compose cp rsg:/data/initial-admin-password .
```

| Variable, in `.env` or the shell | |
|---|---|
| `RSG_SECRET_KEY` | required. Keep `.env`: without the same key the secrets in the database cannot be read |
| `RSG_INITIAL_ADMIN_PASSWORD` | optional, see "First sign-in" |
| `RSG_PUBLISH` | optional: where the gateway answers on the host. Default `127.0.0.1:8080`, this host only; `8080` is every interface, and then HTTPS belongs in front of it |

- Upgrade: take the new release's `docker-compose.yml`, which names its image, then `docker compose up -d` again, after the steps of "Upgrade".
- `docker compose down` keeps the volumes; `docker compose down -v` deletes the gateway's data and the database.
- Back up the two volumes and `.env`.

## Run the binary

1. Copy `rsg.example.yaml` to `rsg.yaml`. Set `database.dsn`, `secret_key`, `data_dir` and `listen` (`0.0.0.0:8080` to answer on every interface). Every key has an `RSG_*` environment variable, listed at the top of the file.
2. Start it: `rsg -config rsg.yaml`. It applies the database migrations, then listens.
3. For HTTPS, set `tls.cert` and `tls.key`, or put a reverse proxy in front and list its address in `trusted_proxies`.

`rsg -version` prints the release.

## Run the image

Load the tar into the container runtime (`load -i rsg-<version>-image-linux-amd64.tar`); the image is `rsg:<version>`. It reads no config file, only variables:

| Variable | |
|---|---|
| `RSG_DATABASE_DSN` | required |
| `RSG_SECRET_KEY` | required |
| `RSG_INITIAL_ADMIN_PASSWORD` | optional, see "First sign-in" |
| `RSG_TRUSTED_PROXIES`, `RSG_LOG_LEVEL`, the others of `rsg.example.yaml` | optional |

It listens on 8080, runs as uid 65532 and writes only to the volume `/data`.

## Install the chart

Push the image to a registry the cluster can pull from, then:

```
helm install rsg rsg-<version>.tgz \
  --set image.repository=<registry>/rsg \
  --set secrets.databaseDSN=<dsn> --set secrets.secretKey=<key>
```

- `existingSecret` names a Secret with the keys `database-dsn`, `secret-key` and, optionally, `initial-admin-password`, in place of the two `secrets.*` values.
- `persistence.*` sizes the `/data` volume; `ingress.*` exposes the service. The ingress controller must allow large uploads.
- `replicaCount` above 1 runs one leader and standbys; it needs `ha.podCIDR` and a blob store every replica reaches (`ha.sharedBlobsClaim`, or S3 with `ha.s3Only`).

`values.yaml` in the chart documents every value.

## First sign-in

The first start creates one administrator, `admin` unless `initial_admin.username` says otherwise. Its password is `initial_admin.password` (`RSG_INITIAL_ADMIN_PASSWORD`); when that is empty, a random one is written to `<data_dir>/initial-admin-password`. Sign in, change it, and delete the file.

## Check it

| Address | Answers |
|---|---|
| `/healthz` | 200 while the process runs |
| `/readyz` | 200 when the database and the blob stores answer |
| `/metrics` | Prometheus metrics |
| `/` | The web UI |

## Upgrade

1. Read the release's section in `CHANGELOG.md`.
2. Back up the database.
3. Replace the binary or the image and start it. Pending migrations are applied at start; with several replicas, only the leader applies them.

The schema only moves forward. To go back to the release before, restore the backup taken in step 2 and start the old release.

## Back up

Three things, and a restore needs all of them: the PostgreSQL database; the blob stores (`<data_dir>/blobs` and any other directory or S3 bucket configured as one); the secret key.
