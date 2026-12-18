# Trial: GitOps Promoter with the Argo CD Source Hydrator

Replaces the PR automation from `source-hydrator-migration.md` Step 5 (`homelabctl` + GitHub Actions). The hydrator stays; GitOps Promoter (v0.51.0, chart 0.30.0) opens and updates the `environments/<app>-next` to `environments/<app>` PR and merges it. The PR diff is the rendered `manifest.yaml`.

No cron. Triggers are events: the GitHub App webhook (push to `-next`) enqueues the reconcile. The controller's own 5m requeue is only a backstop.

## Shape
- One `PromotionStrategy` + `DependentsSuccessfulCommitStatus` per app, one environment each: branch `environments/<app>` (active), `environments/<app>-next` (proposed). Matches the current hydrator naming, no rename needed.
- Everything lives in `promoter-system`: controller, `ScmProvider`, `GitRepository`, the App key Secret, strategies. Rendered by `charts/gitops-promoter` from `infra/gitops-promoter/environments/homelab/homelab.yaml` (`promotion.apps` list).
- `autoMerge: false` everywhere to start. PRs are opened and kept current; merge by hand.
- `gitops-promoter` is hydrated by Argo CD and promoted by its own `PromotionStrategy` like every other app (`environments/gitops-promoter`). The PR is opened by the running controller and merged by hand (`autoMerge: false`). The first PR that adds this strategy has to be opened and merged manually once. If a release breaks the controller, merge or revert the hydrated PR by hand: the Application and hydrator do not depend on Promoter.

## Known constraints (verified in v0.51.0 source and docs)
- Merges with a merge commit only (`MergeMethod: "merge"`, roadmap #673 for squash). The squash decision from Step 4 does not apply; merge commits sync cleanly (Step 4).
- `-next` branches must not be auto-deleted. Repo has `delete_branch_on_merge: true`.
- GitHub App required (no PAT path for GitHub). Needs Checks, Contents, Pull requests: read/write.
- No diff-based gate. `GitCommitStatus` sees commit metadata only, so the "label-only chart bump auto-merges" rule needs a `WebRequestCommitStatus` backed by our own classifier. Out of scope for the trial.
- Re-hydration without a dry commit (Argo CD 3.7+) is not promoted. Argo CD is 3.6.6 today.
- API is `v1alpha1`.

## Owner actions
1. Create a GitHub App on `kdwils/homelab`: Checks, Contents, Pull requests (read and write). Webhook: event Push, URL below, no secret support in the receiver. Install it on the repo. Note the App ID (and installation ID, optional).
2. Seal the private key: `kubeseal` a Secret `github-app-promoter` in `promoter-system`, key `githubAppPrivateKey`. Put it under `homelab.sealedsecrets` in `infra/gitops-promoter/environments/homelab/homelab.yaml` (same shape as cert-manager's).
3. Protect `environments/*-next` from deletion only (ruleset, restrict deletions; leave force push allowed, the hydrator rewrites them). Otherwise merging the PR deletes `-next`.
4. Webhook: host `promoter.kyledev.co` (HTTPRoute `POST /` only, CrowdSec ext-auth, `cloudflared` ingress entry) is in this change. Create the proxied DNS record for it pointing at the tunnel (CNAME `<tunnel-id>.cfargotunnel.com`) unless that is managed elsewhere, and set the GitHub App webhook URL to `https://promoter.kyledev.co/` (JSON, Push event). The receiver has no signature check, so the route is limited to `POST /`.
5. Then set `promotion.enabled: true` and the `appID` in the values file.

## Rollout
1. Merge this PR to `main`. Hydrator creates `environments/gitops-promoter-next`; merge its PR by hand (as blog-dev, Step 3). Controller and CRDs come up; `promotion.enabled` is still false.
2. Do owner actions 1-3, set `promotion.enabled: true`, merge, merge the hydrated PR.
3. Make a trivial `blog-dev` change. Expect: `-next` update, then a Promoter PR within seconds (with webhook) or <=5m (without).
4. Merge it by hand. Check Argo CD sync and that `-next` still exists afterwards.
5. If good: add apps to `promotion.apps` one at a time as they move to the hydrator (Step 8), and remove `homelabctl` work.

## Open
- Auto-merge policy for the `homelab-chart` label-only bump: classifier behind `WebRequestCommitStatus`, or accept manual merges.
- Whether to add `ArgoCDCommitStatus` health gating (needs per-app keys).
- Does the hydrator's squash/notes handling cope with Promoter's merge commits (Step 4 says merge commits are fine; confirm with a real Promoter merge).
- Branch/ruleset interplay with Argo CD's PAT pushing `-next`.
