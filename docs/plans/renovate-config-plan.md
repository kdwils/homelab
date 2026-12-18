# Plan: replace Kargo version bumps with Renovate (next step)

Next step after the hydrator + Promoter migration. Kargo is only used for two things now: per-app Warehouses that open PRs bumping image tags and chart versions on `main`, and the `kargo` / `kargo-tasks` apps themselves. Renovate takes over the bumps, then Kargo is decommissioned (section 6).

Read `AGENTS.md` (Git Rules, Fix Quality Rules) first. PRs only, merge with `--merge`, no pushing to `main`.

## 1. Current state
- `renovate.json` does not exist (AGENTS.md still describes one). The Mend Renovate app is installed on the repo.
- `apps/kargo/resources/projects/*.yaml`: 44 projects. Each Warehouse watches an image or a Helm chart plus `charts/homelab/**`; the Stage runs `yaml-update` / `helm-update-chart`, commits, and opens a PR against `main`.
- Image tag lives at `<alias>.deployment.image.tag` (and `repository`) in `<project>/<app>/environments/**/homelab.yaml`.
- Chart versions live in `charts/<component>/Chart.yaml` `dependencies[]`, with `Chart.lock` and cached `charts/**/charts/*.tgz`.

## 2. What Renovate must cover (inventory from the Warehouses)
Constraints below are what Kargo enforces today. Reproduce them as `packageRules`, or drop them on purpose and note why.

**Images** (tag in values files)
| App | Image | Kargo constraint |
|---|---|---|
| blog | ghcr.io/kdwils/blog | ^1.0.0 (dev and prod tags together) |
| bazarr / radarr / sonarr / prowlarr | linuxserver/* or ghcr.io/linuxserver/* | ^1 / ^6 / ^4 / ^2 |
| blocky | ghcr.io/0xerr0r/blocky | ^0.35.0 (minor pin) |
| bluesky | ghcr.io/bluesky-social/pds | ^0.4.0 |
| byparr, flaresolverr | ghcr.io/thephaseless/byparr, ghcr.io/flaresolverr/flaresolverr | ^3 |
| cloudflared | cloudflare/cloudflared | ^2026.0.0 (calver) |
| mealie, rss (freshrss), vaultwarden, transmission | upstream images | ^3 / ^1 / ^1 / ^5 |
| pocketid | ghcr.io/pocket-id/pocket-id | ^3.0.0-0 (prereleases allowed; security critical, pinned) |
| kube-vip | ghcr.io/kube-vip/kube-vip | ^1.2.0 |
| events, mediaz, plex | ghcr.io/kdwils/events, ghcr.io/kasuboski/mediaz, plexinc/pms-docker | no constraint; check each tag scheme (plex tags are `<ver>-<hash>`) |

**Helm charts** (`charts/*/Chart.yaml`): argo-cd, alloy, loki, tempo, cert-manager, cilium (`~1.20.0`, minor pin), cnpg, coder, crowdsec, envoy-gateway (`^1.10.0`), envoy-proxy-bouncer, headlamp, kube-prometheus-stack, kyverno, longhorn, metallb, nats, seerr, sealed-secrets, tailscale-operator, vpa, plus `homelab-chart` (`oci://ghcr.io/kdwils/charts`). Most had no upper bound (`>=0.0.0`).

Not covered by Kargo and not in scope here: Pattern B images (see `pattern-b-hydration-plan.md`).

## 3. Configuration design
1. Add `renovate.json` (`config:recommended`, `timezone`, Monday-morning schedule as in AGENTS.md).
2. **Helm charts:** built-in `helmv3` manager handles `Chart.yaml`. Updating `Chart.lock` and the cached `.tgz` needs `helm dependency update` run by Renovate. Mend-hosted Renovate may not allow that; decide between (a) `postUpgradeTasks` (self-hosted only) and (b) a small GitHub Action that regenerates `Chart.lock` and `charts/*.tgz` on Renovate branches. The hydrator does not need the `.tgz` files if it can pull dependencies, but test this first (section 6).
3. **Image tags:** Renovate's `helm-values` manager reads `image: {repository, tag}` blocks only in files matching its pattern. Add `managerFilePatterns` (or `fileMatch` on older versions) for `^(apps|infra|media|monitoring)/.+/environments/.+/homelab\.yaml$`. Verify it detects nested `<alias>.deployment.image` blocks, otherwise add a `customManagers` regex.
4. **Constraints:** `packageRules` with `allowedVersions` per package to reproduce section 2 pins (blocky `0.35.x`, cilium `~1.20`, cloudflared calver, pocketid prereleases). Keep security critical apps (vaultwarden, pocketid) on manual review with no automerge.
5. **Grouping:** group `charts/**` minor/patch weekly; group blog dev and prod (same file set). Majors need dashboard approval.
6. **homelab-chart bumps:** every bump re-renders every app and restarts every pod on the shared chart. Put them in their own PR, no automerge, labelled, and state that cost in the PR body (`prBodyNotes`).
7. **Cilium, argocd, envoy-gateway, sealedsecrets, blocky, cloudflared, kube-vip:** manual review, no automerge, labels `critical-infra`.
8. Enable the dependency dashboard. No automerge anywhere to begin with; revisit after a month.

## 4. Validate before relying on it
1. `renovate --platform=local --dry-run=lookup` (or the Mend preview) on a branch: every package in section 2 appears; no unexpected packages; each pinned package respects its pin.
2. Open Renovate's onboarding/first PRs. Confirm one bump of each type produces a correct PR: an image tag, a chart version with `Chart.lock` + `.tgz`, and a `homelab-chart` bump.
3. Merge one of each. The hydrator renders the change and the Promoter opens a PR, so the end to end path is exercised.
4. Confirm the `kargo.akuity.io` stages and Renovate do not both open PRs for the same bump: pause Kargo auto-promotion (`autoPromotionEnabled: false` in the project config) while testing, or accept duplicate PRs and close them.

## 5. Order of work
1. PR: `renovate.json` plus any workflow for lock/tgz regeneration. No Kargo changes.
2. Validate (section 4) on a few low-risk apps (rss, events, a media app).
3. Roll to all apps and charts; leave Kargo warehouses running in parallel for one release cycle to compare.
4. Disable Kargo auto-promotion. Watch for missed updates for 2 to 4 weeks.
5. Decommission Kargo (section 6).

## 6. Exit criteria and Kargo decommission (the step after this plan)
Start only when: Renovate has produced at least one correct PR of every type, no Kargo PR has been the sole source of an update for a cycle, and the owner says go.
- Remove the `kargo` app and `kargo-tasks`, `render-homelab`, `homelab-project`, all per-app projects (`apps/kargo/resources/projects/`), `charts/kargo-projects`, `charts/kargo`, `cleanup-kargo-branches.yaml`, and the remaining `kargo.akuity.io/authorized-stage` annotations (blog-dev, kargo).
- Archive then remove the `homelab` branch; its `manifest.yaml` files are the rollback source for the migrated apps until then.
- Test a hydration with `charts/**/charts/*.tgz` removed before dropping them.
- Rewrite `AGENTS.md` (GitOps Workflow, Kargo, Adding a New Application, Git Rules, Dependency Updates) and `README.md` for hydrator + Promoter + Renovate. Update `promoter-app-migration.md` with the handoff corrections (Helm 4.3.3, `--merge`, cosmetic diffs).
- Remove `tempo` / `coder` from `promotion.apps` or deploy them, so no strategy sits at `Ready=False`.

## 7. Open questions for the owner
- Mend-hosted or self-hosted Renovate? (decides how `Chart.lock` and `.tgz` are regenerated)
- Keep the cached `.tgz` files, or let the hydrator fetch dependencies?
- Tag schemes for events, mediaz, plex, excalidraw (`latest`): pin to digests, or leave unmanaged?
- Should any group of low-risk apps (media, apps) automerge after a trial period?
