# sidera-sops-plugin

- **Status:** Implemented, for 0.1.0
- **Builds on:** sidera's `.specs/sidera-secret-sources.md` §6 (the backend `sops`) and §7 (threat model); sidera 0.10.2

What this repository adds to sidera's spec:

1. **Library.** The packages of `github.com/getsops/sops/v3` that read the stores, decrypt the tree and check the MAC, but not its `decrypt` package. That one finds its keys by itself: in `SOPS_AGE_KEY*` variables, in files of the home directory, through commands, and with PGP, cloud KMS and Vault keys that the file names. A file of the project must not choose where the plugin connects or what it runs.
2. **Keys.** Only `AGE-SECRET-KEY-...` identities, given in the setting `age_identity`: no SSH keys, and no `AGE-PLUGIN-...` ones, which run a program. Other recipients of a file are ignored.
3. **Key groups.** A file with more than one key group (Shamir's secret sharing) is refused with `invalid_argument`.
4. **Files.** Opened through `os.Root` at the project's root, which refuses `..`, absolute paths and symlinks that leave it. The extension gives the format: `.yaml`, `.yml`, `.json`, `.env`, `.ini`. A YAML file with several documents is refused.
5. **Locations.** `FILE#KEY.PATH`: one `#`; keys divided by dots, each followed by any number of `[n]`. A key that itself holds a dot or a bracket cannot be named. In an INI file, the first key is the section. `FuzzLocation` checks the parser.
6. **Values.** A string is given as it is; any other value, a mapping or a list included, as its JSON. A key with no value (`null`) is `not_found`: an empty password is never sent by mistake. Comments of lists do not count as items.
7. **Cache.** Each file is decrypted once and kept in memory until sidera stops the plugin, at the end of the run. There is no lease. A failure is not cached.
8. **Errors.** No file, no key, or a null: `not_found`. No identity opens the file, or the file cannot be read by this user: `permission`. Anything else, a failed MAC included: `invalid_argument`. The text of the library's own errors is left out, because it can quote the file; its logs are off for the same reason.
9. **Tests.** Files encrypted in the test with throwaway keys, through `sdktest.SecretSource`; `make lab` runs sidera itself with the plugin, on a file made by the `sops` program itself.
