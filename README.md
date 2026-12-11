<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="docs/assets/logo-light.svg">
    <img src="docs/assets/logo-light.svg" alt="Repository Secure Gateway" width="720">
  </picture>
</p>

<p align="center">
  A repository manager that checks what it serves.
</p>

---

Repository Secure Gateway (`rsg`) sits between your builds and the places packages come from. It hosts your own packages, caches the public ones, and before a file leaves it decides, from advisories it holds itself, whether that version may be served. A build that asks for a malicious or a vulnerable version is told why it was refused, or is quietly given the newest version that is allowed.

It is one static binary with its web UI inside, and PostgreSQL is the only service it needs.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/how-it-works-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="docs/assets/how-it-works-light.svg">
    <img src="docs/assets/how-it-works-light.svg" alt="How the gateway works. A package from a public registry is stored, passes three checks in order (malicious, whitelist, policy rules) and is served to the build. Then an advisory names another package as malicious: it is stopped at the first check, the build gets a 403 with the reason, and the audit log records it." width="720">
  </picture>
</p>

## Use cases

### Supply chain security

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/supply-chain-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="docs/assets/supply-chain-light.svg">
    <img src="docs/assets/supply-chain-light.svg" alt="A registry's index lists three versions of a package. An advisory names the newest as malicious: the gateway takes it out of the index the build reads, so the build installs the newest version that is allowed. A direct download of the blocked version answers 403." width="720">
  </picture>
</p>

| You need to | What RSG does |
|---|---|
| **Keep a malicious package out of every build** | <ul><li>A version with a malicious-package advisory is always blocked, in every repository that holds it, through groups too.</li><li>A whitelist cannot let it through.</li><li>Only an explicit exception can.</li></ul> |
| **Keep known-vulnerable versions out** | <ul><li>Policy rules block or warn by severity, by CVSS score and by whether a fix exists.</li><li>A rule applies to one repository or to all of them.</li></ul> |
| **Let builds keep working when a version is blocked** | <ul><li>The blocked version is removed from the index the client reads (npm packument, PyPI simple page, `maven-metadata.xml`, Go version list), so the resolver picks the newest allowed version by itself.</li><li>A direct download of the file answers 403 with the rule and the advisory that stopped it.</li></ul> |
| **Allow only what was approved** | <ul><li>A repository's whitelist turns it to default deny: only the listed packages and version ranges are served.</li></ul> |
| **Make an exception without opening the gate** | <ul><li>An exception names one package and its versions, has a reason, an approver and an expiry, and is written to the audit log.</li><li>It stops applying when it expires.</li></ul> |
| **React when the advisory arrives after the download** | <ul><li>Stored components are evaluated again whenever the advisory data changes.</li><li>A version that became malicious is quarantined, an alert is raised, and the malware exposure report lists who downloaded it, when and from which repository.</li></ul> |
| **Check container images** | <ul><li>The bundled scanner runs offline on each stored image, for operating system and language packages, against vulnerability databases a gateway job downloads.</li><li>A pull is checked against the scan's findings.</li></ul> |
| **Work without Internet access** | <ul><li>Advisory data is imported from the same zip files the public source publishes, through the UI or the API.</li><li>A policy check never calls an outside service: it reads the gateway's own database.</li></ul> |
| **Trust operating system packages** | <ul><li>Debian, RPM and Alpine proxies verify the upstream's signature before they serve an index, and serve it signed with the gateway's own key.</li><li>Policy uses the advisories of the distribution release the repository names.</li></ul> |
| **Not be harmed by a broken upstream** | <ul><li>A truncated or corrupted response is never cached.</li><li>Credentials are not forwarded when an upstream redirects to another host.</li><li>Cached content keeps being served while an upstream is down.</li></ul> |
| **See where the risk is** | <ul><li>A risk overview counts vulnerable and malicious components per repository.</li><li>A component's page lists its stored versions, the decision for each with the checks behind it, and its advisories with affected and fixed versions.</li></ul> |
| **Prove what happened** | <ul><li>Configuration changes, security changes and every blocked or warned download are in the audit log with the actor and the reason.</li><li>Notifications go out as signed webhooks or e-mail.</li></ul> |

A decision is made in a fixed order: a malicious version is blocked, unless an exception names it; then the repository's whitelist, when it is on; then the policy rules, unless an exception covers the version.

### Access control

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/access-control-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="docs/assets/access-control-light.svg">
    <img src="docs/assets/access-control-light.svg" alt="A user holds a role, the role grants a privilege, and the privilege is limited to a content scope. A request for a path inside the scope passes each of them and is served; a request for a path outside the scope is stopped there and answers 403." width="720">
  </picture>
</p>

| You need to | What RSG does |
|---|---|
| **Decide who may read and who may publish** | <ul><li>Users, nested roles and privileges per repository, format and action.</li></ul> |
| **Give a team only its part of a repository** | <ul><li>Content scopes limit a privilege to paths such as `/com/team-a/**`.</li><li>A shared scope is edited once for every privilege that uses it.</li></ul> |
| **Use the company's sign-in** | <ul><li>Local accounts, LDAP or Active Directory with group mapping, OpenID Connect and SAML 2.0.</li></ul> |
| **Let build tools sign in** | <ul><li>User tokens for `mvn`, `npm`, `pip`, `go` and `docker`, with an expiry and an optional scope.</li><li>A revoked token stops working at once.</li></ul> |
| **Publish something openly** | <ul><li>Anonymous read is a switch per repository.</li></ul> |

### Repositories

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/repositories-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="docs/assets/repositories-light.svg">
    <img src="docs/assets/repositories-light.svg" alt="A build asks one address, a group repository, which answers from its members in order. Your own package is found in the hosted member. A public package is not there, so the proxy member fetches it from the public registry, keeps it and serves it. Asked for again while the registry does not answer, it is served from the cache." width="720">
  </picture>
</p>

| You need to | What RSG does |
|---|---|
| **One place for every kind of package** | <ul><li>Maven, npm, PyPI, Go, Docker (OCI), Helm, Debian (apt), RPM (yum), Alpine (apk) and raw files.</li></ul> |
| **Host your own, cache the public ones, serve both at one address** | <ul><li>Hosted, proxy and group repositories.</li><li>A group answers from its members in order and merges their metadata.</li></ul> |
| **Builds that survive an upstream outage** | <ul><li>Proxies cache with separate lifetimes for files, metadata and missing paths, revalidate conditionally, and stop calling an upstream that keeps failing until it answers again.</li></ul> |
| **Not store the same bytes twice** | <ul><li>Storage is content-addressed on a local directory or S3: equal files, such as shared image layers, are stored once.</li></ul> |
| **Keep storage from growing forever** | <ul><li>Cleanup policies by last download, publish date, name and number of versions kept, with a preview of what would go.</li><li>Components with a malicious finding are kept.</li></ul> |
| **Run it in production** | <ul><li>A non-root container image and a Helm chart.</li><li>Several replicas as one leader and standbys.</li><li>Prometheus metrics, health endpoints and JSON logs.</li><li>A REST API, described in OpenAPI, for everything the UI does.</li></ul> |

## Supported formats

| Format | Hosted | Proxy | Group |
|---|:-:|:-:|:-:|
| Maven | ✔ | ✔ | ✔ |
| npm | ✔ | ✔ | ✔ |
| PyPI | ✔ | ✔ | ✔ |
| Go | | ✔ | ✔ |
| Docker (OCI) | ✔ | ✔ | ✔ |
| Helm | ✔ | ✔ | ✔ |
| Debian (apt) | ✔ | ✔ | ✔ |
| RPM (yum) | ✔ | ✔ | ✔ |
| Alpine (apk) | ✔ | ✔ | ✔ |
| Raw files | ✔ | ✔ | ✔ |

Raw repositories have no policy: they hold files, not versions of packages.

## Run it

With Docker, the gateway and its PostgreSQL start from the [compose file](docker-compose.yml):

```
echo "RSG_SECRET_KEY=$(head -c 32 /dev/urandom | base64)" > .env
docker compose up -d
docker compose cp rsg:/data/initial-admin-password .    # the password of "admin"
```

Then open http://127.0.0.1:8080.

A release holds the binaries, the container image, the Helm chart, the compose file and a config template. To run the binary with an empty PostgreSQL database:

```
cp rsg.example.yaml rsg.yaml    # set database.dsn, secret_key, data_dir, listen
rsg -config rsg.yaml
```

The first start applies the database migrations and creates one administrator. Requirements, Docker Compose, the container image, the chart, the first sign-in, upgrades and backups are in [docs/INSTALL.md](docs/INSTALL.md). What each release holds is in [docs/CHANGELOG.md](docs/CHANGELOG.md).

## Develop

The scripts in `scripts/` build, test and run everything; each says what it does in its head. `scripts/check-repo.sh` holds the repository's rules, and git runs it on every commit. Why the gateway is built as it is: [docs/DECISIONS.md](docs/DECISIONS.md).

```
scripts/dev-services.sh up    # PostgreSQL, S3, LDAP and an identity provider, as containers
scripts/run.sh                # build and run on 127.0.0.1:8080
scripts/test.sh               # vet and test
```

Commits follow [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/). A release is made from the repository's Actions tab: run the Release workflow and choose which part of the version to raise.

## Security

To report a vulnerability in the gateway itself, see [docs/SECURITY.md](docs/SECURITY.md).

## License

[Apache License 2.0](LICENSE).
