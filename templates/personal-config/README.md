# Starter personal GAP config

This folder is the starting point for your own GAP config. GAP core (`global/AGENTS.md`) holds neutral duties only. Your style, review, plan, version-control and task choices belong in a personal config that lives on your machine, outside the GAP checkout.

## Start

1. Run `gap policy init --dry-run` to see what it would create, then `gap policy init`. It copies each `*.example` file here into `~/.config/gap/` without the suffix. It never replaces a file that is already there, and it never writes `~/.config/gap/gap.toml`.
2. Edit `~/.config/gap/policy/AGENTS.md` and the files under `~/.config/gap/policy/docs/`. Delete what you do not want.
3. Merge any keys you want from `gap.toml.example` into `~/.config/gap/gap.toml` by hand.
4. Run `gap policy show --sources`, then `gap sync`.

`gap sync` publishes core first, then your `policy/AGENTS.md` between its own personal markers in the same GAP block. The project's own `AGENTS.md` still wins over both.

## What is private

Your `~/.config/gap/` folder is yours. GAP never uploads it and never fetches it. Keep it in a private repository if you want history. Do not copy machine paths, account names, hostnames or tokens into this public template.
