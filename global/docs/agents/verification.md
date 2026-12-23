# Verification / adversarial gate

Claim is not proof.

## Rules

- Reproduce bugs in an end-user-like path before fixing.
- Run the project's real tests / checks you can reach.
- Before any PR or MR is raised, whatever the size, get an adversarial review of the change on a different model family or provider than the one that wrote it (Claude reviewed by GPT or Gemini). A different alias or route to the same model does not count. Name the reviewer model inside the PR or MR body's TL;DR; the template has no other slot. Fix the findings first.
- If no qualifying reviewer model is available, stop and ask the human. Do not raise the PR or MR and do not review your own work as a substitute.
- Fix lint / test failures / flakiness you touch or clearly unblock; do not ignore red you introduced.
- Markdown rules alone are not a hard edge - hooks, CI, and sandboxes still matter.

## Done checklist

- [ ] Repro or reason it could not be reproduced
- [ ] Tests / checks run (name them)
- [ ] Adversarial review done by a different family or provider, reviewer named in the PR or MR TL;DR, findings fixed (none available: blocked, no PR or MR raised)
