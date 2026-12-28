# AGENTS.md - Project Guidelines (sidera-sops-plugin)

## Build, Test, and Lint Commands
* **Run Tests:** `go test -v ./...` (with coverage, as CI: `make test`)
* **Run Specific Test:** `go test -v ./internal/command/version -run TestLatest`
* **Integration:** `make lab` encrypts a file with the `sops` program and runs sidera itself with the plugin. Run it after any change in `internal/sops`, and after an update of the SOPS library
* **Lint:** `make lint` (gofmt, go vet, golangci-lint with gosec); every build runs it first
* **Build Binary:** `make` (goreleaser, single target, into `dist/`); `sidera plugin install sops@VERSION FILE` installs it into a project
* **Release:** `make release-[major|minor|patch]` depending on whether we are increasing the major, minor or revision level in semantic versioning (e.g. v1.2.3); the tag push runs the Release workflow
* **Before committing:** `make secrets` (gitleaks and TruffleHog, history and working tree) and `make vuln` (govulncheck)
* **Other arguments:** run `make help` to get a list of available command line switches.

## Spec-Driven Development (SDD) Workflow
1. **Never code blind:** All new features or non-trivial bug fixes must have an approved specification before writing implementation code. The plugin's is §6 and §7 of [sidera-secret-sources.md](https://github.com/dihedron/sidera/blob/main/.specs/sidera-secret-sources.md) in sidera's repository, with [sidera-sops-plugin.md](.specs/sidera-sops-plugin.md) here; new ones go in `.specs/` here.
2. **Plan first:** Always use Claude's `/plan` mode to review requirements against the codebase before editing files.
3. **Threat Model:** Whenever developing a complex solution, check that there is a Threat Model in the spec, ask for one otherwise, and take it into account when designing the solution itself and writing the code.
4. **Test-Driven Implementation:** Write unit or integration tests matching the acceptance criteria in the spec *before* writing the implementation code.
5. **Compliance Audit:** Before finishing a task, verify that the implementation matches the API contracts, data models, and edge cases defined in the active spec.
6. **No Secrets in Commits:** Before committing anything, check with all available local tools (e.g. gitleaks, trufflehog; `make secrets`) that no secrets are in the sources being committed. 
7. **No vulnerable dependencies in Commits:** Before committing, run govulncheck (`make vuln`) and check that there are no vulnerable dependencies in `go.mod`.
8. **No unneeded backward compatibility:** Backward compatibility is not necessary (and should be avoided if it complicates code, introduces warts or hinders comprehension of the design and the code) until a product's major version (e.g. v1.0.0) is released, and even then it may be worth evaluating costs and benefits of keeping the product backward-compatible versus bumping the product's major version. Always ask for the user's choice unless the decision is trivial.
9. **Fuzzy Testing and Benchmarking:** Propose fuzzy testing and benchmarking when reasonable; parsers of untrusted input (the locations of references, anything the plugin parses itself rather than the SOPS library) always get a fuzz target. `make fuzz` runs them all.
10. **Lab Testing:** Whenever applicable, propose to set up a lab environment to cover complex integration scenarios. For this plugin this means files made by the real `sops` program (`make lab`).
11. **Up-to-date Documentation:** Always keep documentation up to date and aligned with the code and the product behaviour.
12. **Publish Documentation:** The sidera-sops-plugin Manual (`docs/`), with parts for setup, operation and architecture and design, is AsciiDoc set as a PDF by aldvs in the `sidera` theme (`make docs`), attached to every release; `go test ./docs` keeps its reference and its lists complete. The README documents every operation, with an example; sidera's manual covers the engine.
13. **Sane Commits:** before every commit, run `go test ./...` (and `make lint`), unless the commit changes no code and no test input (documentation only). Check that everything is still sane.
14. **Overnight Runs:** Any run that takes hours (soak and chaos runs, full lab rebuilds, release-run campaigns) is written up as a plan and run in an overnight, unattended session, never started in the middle of a working day: propose it, say how long it takes, and report the outcome in the morning.
15. **Hourly Checks:** Any soak, campaign or other lengthy test (more than about an hour) is checked every hour while it runs (a scheduled check, not an occasional glance): is it still running, are failures or errors growing, is the lab healthy (hosts reachable, disk). On a real product failure, evaluate whether to stop, fix and restart on the fixed code; failures of the lab or tooling are fixed in the lab. Report each check in a line.
16. **Coverage:** The target is 80% statement coverage. Reach it progressively: every piece of code a change touches or adds ends at 80% or more (Codecov enforces it on the patch); the rest is backlog, and the project figure only rises.
17. **Commit and PR names:** New commits and PR/MR titles use Conventional Commits.
18. **README on release:** Before tagging a release (`make release-*`), update README.md's Status section in the tagged tree: the version, the sidera versions it works with, a "New in X.Y.Z" list (with "Before upgrading" when an operation's arguments or results changed) and the known limits.
19. **Up-to-date dependencies:** Keep dependencies at their newest versions, and `main` at or ahead of Dependabot's PRs (merge or close them). A two-week cooldown after an upstream release is fine, but a release that fixes a security issue goes in at once. Update with `go get -u ./...` and `go mod tidy`, run govulncheck, and read the release notes for security fixes. sidera's SDK is taken at a tagged release.
20. **Documentation that the editor shows:** everything that a course can see is documented in the format that sidera's language server (`sidera lsp`) and the VS Code extension (`sidera-vscode`) read ([sidera-language-server.md](https://github.com/dihedron/sidera/blob/main/.specs/sidera-language-server.md) §2): the plugin, with its secret backends and its fleet source if it has them, its endpoint and every operation (`Doc`: a first sentence that stands alone, then paragraphs, with `Fails:` and `Example:` where they help), every argument, setting and result (its `doc` tag), and every `.star` file outside `testdata/`: a docstring for the module and each function, with `Args`, `Returns`, `Fails` and `Example`, a comment above each public constant, and a `doc` for every setting of `PARAMS`. Nothing new is merged without it, and a change of behaviour changes it in the same commit. Look at the result with `sidera operation show NAME`, in a project that has the plugin, and check a `.star` file with `sidera module show --strict FILE`.

## Coding Style & Architecture Standards
* **Language/Framework:** Go (Golang), standard library first; propose additional libraries where applicable. No cgo: the release binaries are static.
* **Error Handling:** Never swallow errors. Wrap errors using `fmt.Errorf("context: %w", err)` and never panic on data the caller supplies (a reference, a file): return an error. Errors that reach the user name the file and the key, never a value nor the text of the library's errors, and carry a kind (`not_found`, `permission`, `invalid_argument`). Log errors where they occur using `log/slog`; a library takes its logger from the caller and keeps no global.
* **Concurrency:** Use explicit context propagation (`context.Context`) where work can be cancelled; the plugin itself only reads local files.
* **Logging:** Use structured logging (with `log/slog`) with contextual keys (`run_id`, `task_id`, `host`, `op`, `plugin`). Never log raw secrets, tokens, or PII: the plugin never puts a value typed `secret` in a log, a result or an error; the engine's redactor is the second line, not the first.
* **Static text:** Static text (templates, JSON Schemas) lives in its own human-readable file next to its package and is loaded with `//go:embed`; shell code is never built by string concatenation in Go.

## Project Structure Overview
* `cmd/sidera-sops` - The binary: started by sidera it serves the plugin protocol (`sdk.Serve`), started by a person it runs its command line.
* `internal/command` - The command line, with `go-flags`: `version`, compact or verbose, with `-u` to ask GitHub for the latest release.
* `internal/sops` - The plugin: the secret backend `sops`, its setting, the reading and decryption of files with their per-run cache, and the walk to a value.
* `pkg/metadata` - The build metadata injected at link time.
* `.specs/` - Specifications of this repository; the plugin's own is §6 of sidera's `sidera-secret-sources.md` (rule 1).
* `packaging/` - The script that makes the signing key, and its public half.
* `*.mk` - The build: `go.mk`, `help.mk` and `release.mk` are identical in sidera, raphael, veho and ligo (keep them in sync with those copies); `Makefile` and `custom.mk` hold this project's settings and targets. Run `make help`.

## Project Notes
* **License:** AGPL-3.0-only, as sidera-lxd-plugin. The SOPS library (`github.com/getsops/sops/v3`) is MPL-2.0. sidera is under the same license (MIT up to 0.15.0), and talks to the plugin over gRPC, as to a separate program. Do not copy code from this repository into sidera's.
* **The plugin holds the key of the files:** whatever its identity opens, every course of the project may read. The identity comes from `env:` or `file:` only. A value never appears in a log, an error or a result; the engine's redactor is the second line, not the first.
* **Not the `decrypt` package of SOPS:** it finds keys by itself, in the environment, in the home directory and at the servers a file names. The plugin opens a file's key only with the identities of its setting, and tries no recipient other than age's.
* **Only the project's files:** they are opened through `os.Root` at the project's root; no path or symlink leaves it.
* **No backward compatibility before 1.0**, as sidera (rule 8).

## Command line
The plugin's binary has a small command line for a person, built with `github.com/jessevdk/go-flags` as sidera's: `sidera-sops version` prints a one-liner, `-v` the build in detail (application, version, license, author, build and packaging environments), and `-u` asks GitHub for the latest release and says when it is newer.
