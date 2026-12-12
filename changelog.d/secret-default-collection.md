### Fixed

- Report `core.ErrSecretsUnavailable` when saving a secret on Linux finds no default keyring, as when the login keyring was never made or was deleted, instead of failing with "Object does not exist at path"
