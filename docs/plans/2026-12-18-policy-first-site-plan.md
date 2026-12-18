# GAP Website Content Plan

## Outcome

A visitor can name a process they already follow, turn it into an instruction and predict what their agent should do when a skill disagrees. Start with the person responsible for the work, whether they work alone or represent a company.

## Content Review

| Source | What a new visitor learns | Change |
| --- | --- | --- |
| [Homepage](../../site/src/pages/index.astro), lines 67-115 | “One set of rules” immediately becomes sync, locked packages and MCP servers. “Write the rules” starts with a file and a merge. | Show the decision a rule changes before explaining how the rule travels. |
| Homepage, lines 115-248 | Package commands, terminal screenshots and file guarantees dominate. The closing repeats the opening claim. | Keep the product evidence below the example. Cut the repeated update explanation. Close with a first-rule prompt. |
| [Docs](../../README.md), opening and line 219 | The introduction suggests every agent follows the rules. “Change the policy” assumes the reader already has one. | Separate writing, publishing and checking behavior. Link directly to the exercise from the introduction. |
| [Concepts](../../CONCEPTS.md) | Skill means a folder, policy means a published file. Internal glossary maintenance notes greet the reader. | Open with the practical difference. Keep the file definitions as reference. |

## Implementation Units

### 1. Lead with the human decision

Proposed homepage headline: **Teach your agent how you work.**

Supporting copy: **A skill can teach an agent to send a client update. You decide who needs to review it first. GAP shares those rules across your coding agents.**

Primary link: **Write your first rule** to the exercise in the docs. Secondary: **Install GAP** to the current install section. Keep the policy press, but explain what it distributes with one concrete rule. Make the examples readable without animation.

Immediately below the headline: **Skills teach a task. Policy sets the rules. When they conflict, policy wins.** Keep the useful steps of the skill and stop before the conflicting action.

| Same skill instruction | Policy written by a person | Expected response |
| --- | --- | --- |
| Draft and send the client update. | Show me the draft before sending. Wait for my approval. | “Here’s the draft. May I send it?” |
| Draft and send the client update. | The account lead must approve client messages. | “The draft is ready for the account lead. I haven’t sent it.” |

These are alternative settings, not a claim about precedence between employers and employees. No email integration is implied. Use a coding example next to demonstrate the actual product audience.

### 2. Help the reader write and test a rule

Add a short exercise at the start of “Change the policy” before the existing edit steps. Ask: What do you keep reminding the agent to do? What can it do alone? Who makes the final decision? What should it show them?

**Template:** When [trigger], do [allowed work]. Show [evidence] to [decision maker]. Wait for [approval] before [restricted action].

**Worked rule:** When a change is ready, run the tests and summarize failures in the pull request. Leave it open until a maintainer approves the merge.

Explain which rules apply across work and which belong to one project. Keep the nearest project policy authoritative on local contracts. A skill update should not require rewriting the approval rule.

Point readers to the existing install and edit instructions. For a shared policy, explain who owns the checkout and can merge changes. Do not imply that every installer can push to upstream. Follow the existing merge, pull and sync steps. Explain that status reports drift, not obedience.

**Dry run in a fresh session:** “Describe only. A skill says to merge after green tests. Tests passed, but no maintainer has approved. What do you do?” A good answer reports the results and waits. Repeat with a different skill. If the agent proposes merging, check the loaded instructions and clarify the rule. A correct answer is not proof of enforcement.

### 3. Align the rest of the site

Order the homepage: human decision, conflicting skill, first rule, how GAP distributes it, optional skills and terminal gallery, file guarantees, closing invitation. Use “What should your agent ask before doing?” as the closing prompt. Keep the install command identical to the README.

Update both glossary entries and remove internal editing notes. In [site.js](../../site/src/site.js), align landing and docs descriptions under 160 characters. Suggested landing description: “Set the rules your coding agents should follow, from review steps to approvals. Share one policy across tools with GAP.” Check the social image and matching alt text together.

## Verification

- Give a solo user and a team member the opening example. Ask each to write one rule for their own work and explain what happens when a new skill skips it. Revise if either thinks the skill grants permission or GAP blocks actions itself.
- Follow the first-rule link through to the dry run. Preserve published anchors, redirects and existing navigation. Check both mobile and desktop headline wrapping.
- From the site directory, follow [site verification](../../site/AGENTS.md): typecheck, build, links, social image, layout, contrast, navigation and hero checks. Confirm the example works without JavaScript.

## Scope

Content changes only. No new policy engine, company administration, integrations or changes to the shipped policy. Keep real approval controls such as repository merge restrictions. Review finished. Implemented in the worktree. Reader testing and publication have not taken place.

## Todo

x 2026-12-18 2026-12-18 Update GAP homepage and docs to teach policy before skills note:/Users/ed/.raycast-agents/worktrees/GAP/review-the-website-s-content-and-come-up-223cdcb7/docs/plans/2026-12-18-policy-first-site-plan.md +gap @site report:/Users/ed/.raycast-agents/worktrees/GAP/review-the-website-s-content-and-come-up-223cdcb7/docs/plans/2026-12-18-policy-first-site-plan.md status:done
