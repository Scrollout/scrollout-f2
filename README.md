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
| `make test` | Runs only the Go tests, without the other checks |
| `make check-crap` | Calculates the CRAP score of each function. A score above 30 fails the check, see [CRAP score](#crap-score). `make check` includes it. |
| `make mutation-check` | Changes one condition of the Go code at a time and checks that a test fails. It needs minutes. `BASE=<commit>` checks only the lines that are new since then. |
| `make acceptance` | Runs all acceptance tests. `PART=<name>` runs one part, `PART="<name> <name>"` several. |
| `make filter-check` | Sends about 7,600 normal and hostile messages to the filter and compares each reply. `STEP=40` takes only each 40th message of the public collections. |
| `make send TO=<address> MESSAGE=<name>` | Sends one test message: `clean`, `low`, `high` or `gtube` |

`make test`, `make acceptance` and `make filter-check` can run only the relevant tests. Give a regular expression for their names:

| Command | Runs |
|---|---|
| `make test TEST=CircuitBreaker` | The Go tests with this name, and only in their modules |
| `make acceptance TEST=FR-058` | The acceptance tests of one requirement |
| `make filter-check TEST="^hostile/"` | Only the hostile messages |

Each other check also runs alone, e.g. `make check-chart`.

### CRAP score

The CRAP (Change Risk Anti-Patterns) score of a function is complexity² × (1 − coverage)³ + complexity.
The coverage is the number of tested basis paths divided by the complexity. The program `crapscore` of the [shared code](https://github.com/Scrollout/scrollout-f2-shared) calculates it.

- **If a function is above 30:** the output names the missing paths. Add a test for another path, or split the function.
- **Only the fast tests count.** The acceptance tests need the complete system, so they do not count.
- **Shell, awk, and SQL have no measured coverage.** So their complexity can be at most 5.
- **`crap.yaml`** has the kind of each file, the groups of tests that count, and the accepted deviations. If you add a new kind of file, add a pattern for it.
- **All scores** are in `.cache/crap/report.tsv`.

## Directories

| Directory | Content |
|---|---|
| `contracts/` | HTTP contracts: TypeSpec sources and the OpenAPI files made from them |
| `docs/` | [Problems](docs/problems.md): each type of error of the APIs |
| `config-api/` | Settings API and the worker that applies changes |
| `smtp-access/` | Answers the mail server and the filter with the settings in use |
| `admin-ui/` | Web pages for the administrator |
| `mta-in/` | Mail server (Postfix) |
| `content-filter/` | Filter (Rspamd) |
| `keycloak/` | Realm and login pages of the optional identity provider |
| `log-filter/` | Removes times in a wrong format from the logs of some platform programs |
| `deploy/` | Helm chart, platform versions and the local test system |
| `tools/` | Fixed versions of the Go tools, the check scripts, a checker for ignored values in TypeScript, JavaScript and Lua, and the recorders for the CRAP score |
| `tests/acceptance/` | Tests of the complete system |

The Go code that several services use is in the repository [scrollout-f2-shared](https://github.com/Scrollout/scrollout-f2-shared).

## License

[MIT](LICENSE)
