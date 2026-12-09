import type { Repository } from "@/api/types";

export type Snippet = { file: string; text: string };

type Loc = { protocol: string; host: string };

const token = "<YOUR_TOKEN>";

/** Client setup for a repository (spec 013 "Client setup snippets"). */
export function snippet(r: Pick<Repository, "name" | "format" | "type" | "signing" | "apt">, user: string, loc: Loc = window.location): Snippet {
  const { protocol, host } = loc;
  const path = `/repo/${r.name}/`;
  const url = `${protocol}//${host}${path}`;
  const authUrl = `${protocol}//${encodeURIComponent(user)}:${token}@${host}${path}`;
  switch (r.format) {
    case "maven": {
      const settings = [
        "<settings>",
        "  <mirrors>",
        "    <mirror>",
        "      <id>rsg</id>",
        "      <mirrorOf>*</mirrorOf>",
        `      <url>${url}</url>`,
        "    </mirror>",
        "  </mirrors>",
        "  <servers>",
        "    <server>",
        "      <id>rsg</id>",
        `      <username>${user}</username>`,
        `      <password>${token}</password>`,
        "    </server>",
        "  </servers>",
        "</settings>",
      ];
      const deploy = [
        "",
        "<!-- pom.xml: publish here with mvn deploy -->",
        "<distributionManagement>",
        "  <repository>",
        "    <id>rsg</id>",
        `    <url>${url}</url>`,
        "  </repository>",
        "</distributionManagement>",
      ];
      return {
        file: "~/.m2/settings.xml",
        text: [...settings, ...(r.type === "hosted" ? deploy : [])].join("\n"),
      };
    }
    case "npm":
      return { file: ".npmrc", text: `registry=${url}\n//${host}${path}:_authToken=${token}` };
    case "pypi":
      return { file: "pip.conf", text: `[global]\nindex-url = ${authUrl}simple/` };
    case "go":
      return {
        file: "Environment",
        text: [
          `GOPROXY=${authUrl}`,
          "# Private modules are not in the public checksum database; skip it for them:",
          "GONOSUMDB=example.com/your-org/*",
          "# Keep GOFLAGS free of -mod=vendor so modules come from GOPROXY.",
        ].join("\n"),
      };
    case "helm":
      return {
        file: "Shell",
        text: [
          `helm repo add ${r.name} ${url} --username ${user} --password ${token}`,
          ...(r.type === "hosted" ? ["# upload a packaged chart (helm package ./mychart):", `curl -u ${user}:${token} -T ./mychart-1.0.0.tgz ${url}`] : []),
          `helm pull ${r.name}/<chart> --version <version>`,
        ].join("\n"),
      };
    case "raw":
      return {
        file: "Shell",
        text: [
          ...(r.type === "hosted" ? [`curl -u ${user}:${token} -T ./file.tar.gz ${url}tools/file.tar.gz`] : []),
          `curl -u ${user}:${token} -O ${url}tools/file.tar.gz`,
        ].join("\n"),
      };
    case "apt": {
      const key = `${r.signing?.key || "<key>"}.asc`;
      const suite = r.apt?.distribution || "<suite>";
      return {
        file: "Shell (in the Debian or Ubuntu system)",
        text: [
          `curl -fsSL -u ${user}:${token} -o /etc/apt/keyrings/${key} ${url}${key}`,
          `echo "deb [signed-by=/etc/apt/keyrings/${key}] ${authUrl} ${suite} main" > /etc/apt/sources.list.d/${r.name}.list`,
          "apt update",
          ...(r.type === "hosted" ? ["# upload a package built with dpkg-buildpackage:", `curl -u ${user}:${token} -T ./mypkg_1.0-1_amd64.deb ${url}`] : []),
        ].join("\n"),
      };
    }
    case "yum": {
      const key = `${r.signing?.key || "<key>"}.asc`;
      return {
        file: `/etc/yum.repos.d/${r.name}.repo`,
        text: [
          `[${r.name}]`,
          `name=${r.name}`,
          `baseurl=${authUrl}`,
          "repo_gpgcheck=1",
          `gpgkey=${authUrl}${key}`,
          "# gpgcheck=1 also checks each package's own signature: add the publisher's key to gpgkey",
          "gpgcheck=0",
          "enabled=1",
          ...(r.type === "hosted" ? ["", "# upload a package built with rpmbuild:", `# curl -u ${user}:${token} -T ./mypkg-1.0-1.x86_64.rpm ${url}`] : []),
        ].join("\n"),
      };
    }
    case "apk": {
      const key = `${r.signing?.key || "<key>"}.rsa.pub`;
      return {
        file: "Shell (in the Alpine system)",
        text: [
          `wget -O /etc/apk/keys/${key} ${url}${key}`,
          `echo "${authUrl}" >> /etc/apk/repositories`,
          "apk update",
          ...(r.type === "hosted" ? ["# upload a package built with abuild:", `curl -u ${user}:${token} -T ./mypkg-1.0-r0.apk ${url}`] : []),
        ].join("\n"),
      };
    }
    case "docker":
      return {
        file: "Shell",
        text: `docker login ${host}\n# username: ${user}, password: ${token}\ndocker pull ${host}/${r.name}/<image>:<tag>`,
      };
  }
}
