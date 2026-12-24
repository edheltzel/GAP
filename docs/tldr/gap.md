# gap

> Publish one set of agent rules, commands, and skills to every coding agent.
> More information: <https://gap.edheltzel.codes/docs/>.

- Open the interactive terminal UI:

`gap`

- Preview and publish the policy, commands, and package skills:

`gap sync`

- Sync only some groups, skipping the group picker:

`gap sync --only {{policy,package_id}} --yes`

- Start a personal config in `~/.config/gap`, creating only missing files:

`gap policy init`

- Print the policy `gap sync` would publish, or the files it is built from:

`gap policy show {{--sources}}`

- Add skills from a GitHub repository for every project:

`gap add -g {{owner}}/{{repo}}`

- Update an added package to its newest commit (not gap itself):

`gap update {{package_id}}`

- Reinstall drifted skills from the lock:

`gap restore`

- Rank managed skills offline, by keyword and by meaning:

`gap find "{{review my PR}}" --k {{5}}`

- Rebuild the local skill index, downloading the embedding model the first time:

`gap reindex`

- Explain the terms gap uses:

`gap help concepts`
