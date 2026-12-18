# Plan: bring the Pattern B (Kustomize) apps onto the hydrator + Promoter (eventually)

Pattern B apps sync straight from `main` (`targetRevision: HEAD`). Kargo never rendered them, so they were left out of the migration by choice, not because of a technical limit. This plan is to bring them in later for one consistent workflow. Not urgent: do it after Renovate (`renovate-config-plan.md`) and the Kargo decommission.

## 1. Apps
| App | Path | Notes |
|---|---|---|
| excalidraw | `apps/excalidraw/` | single Deployment, image `excalidraw/excalidraw:latest` |
| hoarder | `apps/hoarder/` | mostly commented out |
| monitoring | `apps/monitoring/` | namespace and shared resources for the monitoring project |
| coredns | `infra/coredns/` | cluster DNS |
| nfs-provisioner | `infra/nfs-provisioner/` | storage for the media apps |
| system-upgrade | `infra/system-upgrade/` | k3s upgrade plans, large CRD file |
| kargo-tasks | `apps/kargo/resources/tasks/` | goes away with Kargo, do not migrate |

## 2. Mechanism
The hydrator supports Kustomize as a dry source, so no chart is needed: `drySource.path` points at the directory, no `helm:` block, `kustomize: {}` if needed. The first hydration commits a rendered `manifest.yaml` (kustomize build output) to `environments/<app>-next`, and the Promoter PR shows the rendered diff. Use the same per-app edit as `promoter-migration-handoff.md` (sourceHydrator block, `promotion.apps` entry), minus the `render-<app>` step and the Kargo annotation since none exist.

## 3. Order (lowest risk first, one app per PR)
1. **excalidraw**, **hoarder**: stateless, non-critical. Use as the trial. Check what `kustomize build` produces vs live (`kubectl diff` is a read) before merging.
2. **monitoring**: namespace and shared resources; check pruning behaviour (hydrated output must contain everything currently owned by the Application).
3. **nfs-provisioner**: storage dependency for media pods; confirm no pod template change before the Promoter PR.
4. **coredns**: cluster DNS. One at a time, with rollback ready, ask the owner first.
5. **system-upgrade**: leave last. The large CRD manifest may not push or render; if the hydrated file cannot be pushed, stop and report. Plans in `plans.yaml` must not be re-triggered by a changed object.

## 4. Per-app procedure
1. `kustomize build <dir> > /tmp/new.yaml`; compare with live objects semantically (`kubectl get -o yaml` normalised, same `yq`/`jq` as `hack/hydrate-parity.sh`). Differences are decisions, not blockers.
2. PR to `main` with the Application change and the `promotion.apps` entry. `kustomize build` for the project's `applications` dir must pass.
3. Merge `main` PR (`--merge`), merge the `gitops-promoter` Promoter PR, wait for `environments/<app>-next`, compare the hydrated manifest with the live one, merge the first app Promoter PR.
4. Verify: Synced and Healthy, revision equals `environments/<app>` head, pod ages unchanged, strategy Ready, `-next` branch still present.

## 5. Things to settle first
- What the hydrated manifest looks like when a directory has multiple files or a `kustomization.yaml` with remote bases or patches.
- `ignoreDifferences` and `syncOptions` carry over unchanged.
- Whether to also move image bumps for these apps to Renovate (excalidraw `latest` cannot be bumped; decide on a pinned tag or digest).
- The cost: every change to one of these apps now needs a second PR (the Promoter PR). Accept this for coredns and nfs-provisioner, or leave them on `main` permanently.

## 6. Rollback
Revert the `main` PR: the Application returns to `targetRevision: HEAD` on the directory. There is no Kargo state to restore.

## 7. Stop and ask the owner when
- A hydrated object differs from live in a pod template or PVC.
- A hydrated file will not push.
- Touching coredns, nfs-provisioner or system-upgrade.
