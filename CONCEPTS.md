# Concepts

A skill teaches an agent how to do a task. Policy sets the rules it must follow. **When a skill conflicts with policy, policy wins.** For example, a release skill can prepare a build, but it cannot grant permission to publish it.

## Environment

An ADE contains harnesses. A harness loads skills, commands, and a model. A provider serves models. HIL is the person, not a feature of the harness.

### ADE
Agentic Development Environment. The whole working setup: harnesses, the skills and commands they load, the models they call, and the person in the loop. It is not one harness.
*Avoid:* AI/Agent Development Environment

### Harness
The app you work in, the way a text editor is the app. It loads skills, commands, and a model. It is not the model, and it is not the provider.

### Skill
Reusable instructions for a task, such as preparing a release. A harness loads them from a folder containing `SKILL.md`. A skill is not a command and does not override policy.

### Command
A slash-command file: a short saved invocation in a harness, the way a snippet is a saved edit. GAP copies each one into the command folder of every harness that loads them. It is not a skill.

### Model
The mind that proposes the next action inside a harness. Changing the model does not change the harness. The model is not the provider.

### Provider
Who serves a model, and who holds the account, quota, and auth for that call. One provider can serve many models. The provider is not the harness.

## Policy

### Policy
Rules you or your organization set for the work, such as who must approve a release. GAP publishes the shared rules from `global/AGENTS.md` into each supported harness’s instructions. Publishing a rule does not enforce it.

### GAP
Global Agent Policies: the shared agent policy for coding agents. A nearer project policy wins on that project's local contracts. GAP is edited in one place and published outward. It is not a Stow package, and it is not a second full copy pasted into the home directory.

### Core policy
The neutral duties every GAP user shares, in `global/AGENTS.md` and `global/docs/agents/`. It names no person, harness, model, provider or tool choice. It is not your personal rules.

### Personal config
Your own GAP rules and settings, in `~/.config/gap/` on your machine. `gap sync` publishes `~/.config/gap/policy/AGENTS.md` after the core policy. GAP never uploads or fetches it. It is not part of the GAP checkout.

### Repo config
What builds GAP itself: the `gap` code, its docs, the site and the starter template. It is never published as policy.

### Personal fragment
The part of the GAP block that holds your personal policy, between `<!-- gap:personal:begin -->` and `<!-- gap:personal:end -->`. It is written only when you have a personal config. The project's `AGENTS.md` still wins over it.

### Starter template
The inert example files in `templates/personal-config/` that `gap policy init` copies into `~/.config/gap/`. They are data, not instructions, and `gap sync` never reads them.

### Depth note
A longer explanation linked from the GAP policy. It is not the policy contract.

### Publish
The step that copies the current GAP policy into the files each harness already reads. A harness that already reads another harness's copy does not get its own.
*Avoid:* sync

`gap sync` runs this step and manages skills. Publish names only the policy-copying step.

### Managed skill
A skill selected by a package, through its `gap-utility.toml`, its `names` in `gap.toml`, or the skills `gap add` found and recorded. See [Manage skills](README.md#manage-skills) for installation and drift handling.

<a id="utility"></a>
<a id="component"></a>

### Package
A git repository or local folder that GAP installs at a locked version, the way lazy.nvim installs a plugin. It can hold skills, commands, hooks, and MCP servers. Without a `gap-utility.toml`, `gap add` can read a repo's `.claude-plugin/plugin.json` to find the skills it offers. The default packages are listed in GAP's `gap.toml`; a package you add with `gap add` is a user package with its own [lifecycle](README.md#add-a-package). Declarations: [Packages](README.md#packages).
*Avoid:* component, utility. The code and config still use those words: the `gap.toml` key is `[components.<id>]` and the manifest file is `gap-utility.toml`. In the files, `components` and `utilities` mean package, and `gap-utility.toml` is the package file.

### Manifest
The `gap-utility.toml` at a package's repo root that declares what it installs. Fields and lifecycle: [Publish a package](README.md#publish-a-package).

### Hook
A shell command a package's manifest runs at install, update, uninstall, or doctor time. See [Publish a package](README.md#publish-a-package) for timing and checkout selection. A hook is not a skill and not a command.

### User lock
`~/.config/gap/gap.lock`: the locked versions of packages added with `gap add`. It is the user's own, like `lazy-lock.json`. It is not GAP's `gap.lock`.

### Trust
Permission for a user package to run hooks or register MCP servers without approval for each operation. See [Hooks and trust](README.md#hooks-and-trust) for configuration and approval rules.

## Decisions

### HIL
Human in the loop. A person takes part before an automated step does something consequential. Silence is not agreement. A run with nobody to answer does not proceed as if they had agreed.

GAP's [foreign-file confirmation](README.md#step-4-answer-if-gap-sync-asks-about-a-file) is one such step.
*Avoid:* human-in-the-loop

<a id="distro"></a>

## Default packages

Packages listed in a GAP checkout's own `gap.toml` and locked in its `gap.lock`. GAP itself ships none: its `gap.toml` holds only commented examples, and your packages live in `~/.config/gap/gap.toml`. A fork can list default packages there; `gap list` shows them with source `default`, and overrides and profiles change what one machine or project takes from them.
*Avoid:* distro

<a id="pin"></a>

### Lock
The exact commit and tree a package installs, its locked version, recorded in GAP's `gap.lock` or the [user lock](#user-lock). A ref is a branch, tag, or commit used to resolve it. `gap pin` and `gap update` change a lock; `gap sync` only installs what it records. Commands: [Commands](README.md#commands).
*Avoid:* pin, except in the `gap pin` command and the `pin = true` key, which holds a package at its locked version.

### Store
`~/.gap/store/<id>/<commit>`: a verified checkout of one locked commit. Skills are copied from the store, and a store whose files no longer match the lock is not used.

### Drift
An installed skill that differs from its locked source. `gap status` reports drift, `gap restore` repairs it, and `gap sync` asks before replacing drifted skills.

### Load level
How one package skill installs: `listed` or `always` in the home folders, `project` only in a matching project, `command` or `off` not at all.

### Override
A later `gap.toml`, in `~/.config/gap/` or a project's `.gap/`, that can disable a package or change its ref or a skill's load level. It never writes `gap.lock`.

### Profile
A named override shipped in `profiles/`. `crew` writes project files only, for cloud agents.

### Search index
`~/.gap/index`: the offline index `gap find` reads to rank installed skills by keyword and by meaning. `gap sync` keeps it current and never downloads. `gap reindex` rebuilds it and downloads the embedding model into `~/.gap/models`. `~/.config/gap/find.toml` sets `scope` to `skill` (each skill's `SKILL.md` only) or `all` (every regular `.md` file in the skill folder, skipping hidden folders and `node_modules`). See [Find a skill](README.md#find-a-skill).

## Flagged ambiguities

- "ADE" has also been expanded as AI/Agent Development Environment. This file uses Agentic Development Environment.
- A product name is not a harness, a model, and a provider at once. Say which one you mean.
- "Component" and "utility" are older names for a package. Only the `[components]` config key and the `gap-utility.toml` file name keep them.
- "Command" here means a harness slash command. A `gap` subcommand such as `gap sync` is a CLI command; name it in code.
