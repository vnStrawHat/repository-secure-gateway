# Security policy

## Supported versions

Fixes go into the newest release. Upgrade to it before you report: the problem may already be gone ([CHANGELOG.md](CHANGELOG.md)).

## Reporting a vulnerability

Report it in private: on the repository's **Security** tab, choose **Report a vulnerability**. Do not open a public issue or pull request for it.

Say what you can of:

- the version (`rsg -version`) and how it runs (binary, container image, chart);
- the repository's format and kind (hosted, proxy, group) and the settings that matter;
- the steps, requests or a small script that show the problem;
- what an attacker gains: content that should have been blocked, access without the privilege, data of another user.

You get an answer in the same thread. A confirmed problem is fixed in a new release, named in its changelog, and published as an advisory of the repository once the release is out; you are credited unless you ask not to be.

## What counts

The gateway's own behaviour: a policy decision that can be bypassed, access beyond a user's privileges, a way to make it serve or store content it should refuse, to reach files or hosts it should not, or to read its secrets.

A vulnerability in a package the gateway stores or proxies is that package's: the gateway reports it, it does not own it.
