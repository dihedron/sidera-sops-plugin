<p align="center"><img src="assets/logo/sidera.svg" width="96" height="96" alt="sidera: a white four-pointed star with an S cut out of it, in a starry sky"></p>

# sidera-sops-plugin

The secret source of [sidera](https://github.com/dihedron/sidera) for files encrypted with [SOPS](https://getsops.io) and [age](https://age-encryption.org): a course writes `secret("sops:secrets/prod.yaml#db.password")`, and sidera asks the plugin for the value when an operation needs it. The encrypted files live in the project, next to the courses.

The design is in sidera's repository: §6 and §7 of [sidera-secret-sources.md](https://github.com/dihedron/sidera/blob/main/.specs/sidera-secret-sources.md).

## Status

Version 0.4.0, a preview, for trying the plugin out and commenting on it. Until 1.0.0, its settings may change between releases. It needs sidera 0.13.0 or later, and its packages for Linux 0.23.0.

New in 0.4.0:

- **Packages for Linux**: `.deb`, `.rpm` and `.apk`, for amd64 and arm64. They put the plugin where `sidera plugin install sops` finds it, without a version or a file. A package alone, or its upgrade, changes no project: each one pins the plugin in its `sidera.lock`, as before.

Before upgrading:

- Nothing else has changed. The archive installs as before: `sidera plugin install sops@0.4.0 FILE`.
- The packages need sidera 0.23.0 or later, installed from its own package.

New in 0.3.1:

- **The manual says more**: how a host's SSH key comes from here (`ssh_key`, with sidera 0.18.0), and how courses take their passwords. It also says how `age` 1.4 makes post-quantum keys, which the plugin opens files for.
- The plugin does what it did in 0.3.0. It is built with the SDK of sidera 0.17.0.

There is nothing to do before upgrading.

New in 0.3.0:

- **The range of sidera versions is an interval**, `[0.13.0,)`, as sidera 0.13.0 reads them. The plugin does what it did in 0.2.0.

Before upgrading:

- Install sidera 0.13.0, then this plugin: `sidera plugin install sops@0.3.0 FILE`.
- Write the ranges of your courses again: `REQUIRES = requires(sidera = "[0.13.0,)", plugins = {"sops": "[0.3.0,)"})`.

New in 0.2.0:

- **The plugin says which versions of sidera it works with**: sidera 0.12.0 compares it before it installs or starts a plugin, and refuses one that does not say it, such as the earlier versions of this one.

Before upgrading:

- Install sidera 0.12.0, then this plugin: `sidera plugin install sops@0.2.0 FILE`.
- A course may say which versions of the plugin it works with, in `REQUIRES`.

New in 0.1.0:

- **The backend `sops`**: references `sops:FILE#KEY.PATH`, such as `sops:secrets/prod.yaml#db.users[0].password`, to YAML, JSON, `.env` and INI files of the project. A string gives the string, any other value its JSON.
- **age identities from one setting**, `age_identity`; nothing is read from the environment or the home directory.
- **Checked before use**: a file is decrypted once per run, in memory only, and refused if it was changed without `sops`.
- **The sidera-sops-plugin Manual**, attached to the release as a PDF: setup, operation and architecture and design.

Known limits:

- age only: no PGP, cloud KMS or Vault keys, no SSH keys, no age plugins, and no key groups.
- One document per YAML file; keys that hold a dot or a bracket cannot be named.
- The plugin reads; it never encrypts, edits or rotates a file.

## Install

Check the release, then install the binary into a project:

```bash
repo=https://raw.githubusercontent.com/dihedron/sidera-sops-plugin/main
curl -fsSLO $repo/packaging/signing-key.asc
gpg --import signing-key.asc
gpg --verify checksums.txt.asc checksums.txt      # "Good signature from sidera-sops-plugin packaging"
sha256sum --check --ignore-missing checksums.txt
```

From the package, on Linux, with sidera 0.23.0 or later from its own package; there are an `.rpm` and an `.apk` too:

```bash
sudo apt install ./sidera-sops-plugin_0.4.0_linux_amd64.deb
sidera plugin install sops                      # in the project
```

From the archive:

```bash
tar xzf sidera-sops-plugin_0.4.0_Linux_x86_64.tar.gz sidera-sops
sidera plugin install sops@0.4.0 ./sidera-sops
```

## Use

Encrypt a file for an age recipient (`age-keygen -o keys.txt` prints one), and commit it; never commit `keys.txt`:

```bash
sops encrypt --age age1... --in-place secrets/prod.yaml
```

In `sidera.yaml`:

```yaml
plugins:
  sops:
    age_identity: env:SOPS_AGE_KEY    # or file:.state/keys.txt
```

In a course:

```python
load("@op//file", "file")

REQUIRES = requires(sidera = "[0.13.0,)", plugins = {"sops": "[0.3.0,)"})

def main(ctx):
    for h in ctx.fleet.all():
        file.content(h, path = "/etc/app/db.password", mode = "0600",
                     secret_data = secret("sops:secrets/prod.yaml#db.password"))
```

With sidera 0.18.0, the SSH key of a host or a group can come from here too, in `fleet.star`:

```python
group("web", ssh_key = secret("sops:secrets/ssh.yaml#deploy.private_key"))
```

The manual says more: identities, formats, errors, the threat model.

## Build

```bash
make          # lint, then build for the current platform into dist/
make test     # tests with coverage and the race detector
make lab      # sidera itself with the plugin, on a file made by the sops program
make help     # every target
```

Building needs Go (the version in `go.mod`), [GoReleaser](https://goreleaser.com) v2 and golangci-lint v2.14.

[RELEASING.md](RELEASING.md) says how a release is made.

## License

AGPL-3.0-only; see [LICENSE](LICENSE). The plugin links the packages of SOPS, which are MPL-2.0. sidera is under the same license, and runs the plugin as a separate program.
