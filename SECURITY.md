# Security policy

## Supported versions

Only the latest release of `sukramj.dev/go-hamqtt` receives fixes. The
module is v0.x: a fix ships in the next minor release.

## Reporting a vulnerability

Report it privately through GitHub's private vulnerability reporting:
<https://github.com/SukramJ/go-hamqtt/security/advisories/new>. Do not open a
public issue. Include the version, the package (`publisher`, `discovery`,
`topic`, the `hacheck`/`hadoctor` tools, …), and the messages, payloads or
capture that reproduce it.

## Scope

In scope: anything the broker, or a client that can publish to a topic the
runtime subscribes to, can do to a process using this module — a crash, a
hang, unbounded memory or CPU, a wrong or missing delivery, a retained
message cleared or published where it should not be — and anything a
capture fed to `hacheck` or `hadoctor` can do to the machine or terminal
running them.

Out of scope: the consuming bridge's own code and configuration, and the
device data it hands to `model` and `discovery`; this module trusts them.
The trust model and the broker ACL a deployment needs are in the README's
"Security and trust" section.
