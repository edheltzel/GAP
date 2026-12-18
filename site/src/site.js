/** Site name and description. `gap` alone is ambiguous in search. */
export const siteName = 'GAP: Global Agent Policies';

export const siteDescription = 'Set the rules your coding agents should follow, from review steps to approvals. Share one policy across tools with GAP.';

/** Search description for each docs page, keyed by page id (see repoPages). */
export const pageDescriptions = {
  docs: 'Write your first agent policy, publish it with GAP and test what happens when a skill conflicts with your rules.',
  'docs/concepts': 'Learn how policy differs from a skill, which rules apply to a project and how GAP shares instructions across coding agents.',
};

/** Browser tab and search title for a docs page whose H1 repeats the site name, keyed by page id. */
export const pageTitles = {
  docs: 'Docs',
};

/** Install line from the GAP README. The hero shows this and the copy button reads it. */
export const installCommand =
  'curl -fsSL https://raw.githubusercontent.com/edheltzel/GAP/master/scripts/install.sh | sh';

/**
 * Social preview image for every page. Landing.astro and the docs route resolve
 * `path` against the `site` origin. File: public/og.png, 1200x630.
 */
export const ogImage = {
  path: '/og.png',
  width: 1200,
  height: 630,
  alt: 'GAP: Global Agent Policies. One set of rules for every coding agent.',
};
