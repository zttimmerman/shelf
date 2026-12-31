# Shelf

Shelf is a self-hosted web file browser for a home server. You open your folders on a phone or laptop and look at what is in them, without downloading the files first.

> **Early and personal.** Shelf has no release yet, and it runs on one server: its author's. Shelf cannot change your files yet. Config and behavior can change without notice.

## What works

- Browse and sort folders, and search file names in a folder and everything below it.
- View photos, and play and seek video and audio that your browser supports.
- See thumbnails of JPEG, PNG and GIF files, as rows or as a grid.
- Give each group of people access to only the folders you choose.

Planned: moving between files, reading text files, MKV video and iPhone HEIC photos, then managing files.

## How it is built

- **One container for Unraid 7**, holding a single static Go program and Tailscale. There is no database.
- **Sign-in through Tailscale.** Shelf is reached over your private Tailscale network and admits only the accounts in its config.
- **Security by design.** File access is confined to the folders you mount. Shelf runs no other programs. Your files come from a separate port, so a harmful file cannot act on the signed-in page.

## Documentation

- [Install Shelf on Unraid 7](docs/install.md)
- [Config reference](docs/config.md)
- [Run the development stack](docs/dev-stack.md)
- [Security invariants](docs/security-invariants.md) and how to [report a security problem](SECURITY.md)
- [Product brief](_bmad-output/initiative-shelf-v1/brief.md), and the other plans and decisions beside it

Shelf is written largely by an AI coding agent, Claude Code, directed by the author with the [BMad Method](https://github.com/bmad-code-org/BMAD-METHOD).

## License

Shelf is under the [MIT license](LICENSE). Work by others that it includes is listed in [third-party notices](THIRD_PARTY_NOTICES.md).
