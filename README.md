# Scrollout F2

> **For test systems only.** This version has no malware scan and no sender authentication. Do not use it to protect real mailboxes.

Scrollout F2 is an email gateway. There is no release yet.

## Needs

- Linux with Docker, Docker Compose and `make`.
- All other tools run in containers with fixed versions.

## Commands

| Command | Effect |
|---|---|
| `make start` | Builds and starts the complete system on this machine. `LAN_ADDRESS=<address of this machine>` lets browsers on other computers reach it. |
| `make stop` | Stops the system and keeps all data |
| `make remove` | Stops the system and deletes all data. It asks first. |
| `make check` | Runs static analysis, contract checks and the fast tests |
| `make acceptance` | Runs all acceptance tests. `PART=<name>` runs one part, `PART="<name> <name>"` several. |
| `make send TO=<address> MESSAGE=<name>` | Sends one test message: `clean`, `low`, `high` or `gtube` |

## Directories

| Directory | Content |
|---|---|
| `contracts/` | HTTP contracts: TypeSpec sources and the OpenAPI files made from them |
| `config-api/` | Settings API and the worker that applies changes |
| `smtp-access/` | Answers the mail server and the filter with the settings in use |
| `admin-ui/` | Web pages for the administrator |
| `mta-in/` | Mail server (Postfix) |
| `content-filter/` | Filter (Rspamd) |
| `keycloak/` | Realm and login pages of the optional identity provider |
| `log-filter/` | Removes times in a wrong format from the logs of some platform programs |
| `deploy/` | Helm chart, platform versions and the local test system |
| `tools/` | Fixed versions of the Go tools, the checks, and an own checker for ignored values |
| `tests/acceptance/` | Tests of the complete system |

## License

[MIT](LICENSE)
