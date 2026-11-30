# gap

> Publish one set of agent rules, commands, and skills to every coding agent.
> More information: <https://gap.edheltzel.codes/docs/>.

- Open the interactive terminal UI:

`gap`

- Preview and publish the policy, commands, and package skills:

`gap sync`

- Sync only some groups, skipping the group picker:

`gap sync --only {{policy,package_id}} --yes`

- Show each package's locked version, store, and skill drift:

`gap status`

- Add skills from a GitHub repository for every project:

`gap add -g {{owner}}/{{repo}}`

- Update an added package to its newest commit (not gap itself):

`gap update {{package_id}}`

- Reinstall drifted skills from the lock:

`gap restore`

- Explain the terms gap uses:

`gap help concepts`
