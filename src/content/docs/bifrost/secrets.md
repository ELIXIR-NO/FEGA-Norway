---
title: Secrets on the host
description: Where egadev's secrets live, why staging and previews each keep their own copy, and what to do when one changes.
---

The deploy files are public, so no secret is ever written in one. Every secret egadev needs sits
on the host in an env file, and the compose file only names the file. An `env_file:` entry is
read when the container is created, so the values never pass through heimdall, the rendered
compose file, the deployment record or a log.

## Two trees, two copies

Each kind of deploy resolves `${STACK_PATH}` to a directory of its own, under the host's
`stacks/` directory:

```text
stacks/
├── fega-egadev/            # bifrost up: staging
│   ├── proxy/.env
│   ├── interceptor/.env
│   └── postgres/.env
├── fega-egadev-e2e/        # bifrost run: every preview
│   ├── proxy/.env
│   ├── interceptor/.env
│   ├── postgres/.env
│   └── e2e/.env            # the runner's credentials, preview only
└── shared/                 # ${SHARED_PATH}, readable by both (the public web pages live here)
```

Each tree also holds the other files its deploy file mounts, such as the proxy's keystore and the
postgres init scripts. The preview tree is a full set of its own, not an overlay on staging's.

The separation is enforced. hermod will not let a preview mount anything under `fega-egadev/`, nor
staging anything under `fega-egadev-e2e/`: it drops the other tree's directory from the paths it allows, and nothing falls
back from one tree to the other. A preview reads only the preview tree. When a value there is
wrong, the preview fails, even while staging runs happily on the correct value next door.

The copies are not all identical either, which is why you cannot copy one tree over the other.
The proxy's TSD credentials have to match in both, since both proxies talk to the same TSD. But the preview's
interceptor talks to the mock Central EGA broker instead of the real one, its postgres starts
empty, and `e2e/.env` exists only on the preview side.

:::danger[A rotated secret goes into both trees]
In early December 2026 every preview failed for about a day at the first upload, with an error
from the e2e runner that said nothing about keys:

```text
parsing upload response: invalid character 'I' looking for beginning of value
```

The proxy's `TSD_ACCESS_KEY` had been rotated in `stacks/fega-egadev/proxy/.env` only, so
staging kept working while the preview's proxy was still presenting the old key to TSD. Updating
the copy in `stacks/fega-egadev-e2e/proxy/.env` made the next preview pass.
:::

## When a secret changes

Changing a file on the host is the operator's job, or the job of whoever has host access. If you
are the one who learns that a secret changed (TSD issued a new key, say), tell them, and ask for
**both** trees to be checked. For whoever does the edit, this is the order that keeps staging safe:

1. Tell everyone with a `deploy` key that egadev is paused: no `run` and no `up` until you say
   it is free again. bifrost has no way to freeze a target, and a stopped queue still admits
   previews, so this has to be agreed between people. It matters because staging's containers
   are recreated by the next preview anyone runs, not only by `bifrost up`, so a half-finished
   edit can go live from someone else's run.
2. Wait until `bifrost status` shows nothing running or queued for `fega-egadev`. A status check
   on its own is only a snapshot; it is the pause from step 1 that keeps it that way.
3. Find every env file that carries the variable. For the proxy and the TSD credentials that is
   `proxy/.env` in **both** `fega-egadev/` and `fega-egadev-e2e/`.
4. Change the one line in each file. Do not replace a whole file with the other tree's copy.
5. Finish the host-side follow-up the operator's runbook lists for edited stack files.
6. Run a preview ([Preview a change](../preview/)). It proves the preview tree took the change,
   and its restore recreates staging's containers, which then read the new value too.
7. If staging still runs containers from before the edit, `bifrost up .deploy/fega-egadev.yml`
   from `main` recreates them. Then tell everyone egadev is free again.

The LS-AAI token in `fega-egadev-e2e/e2e/.env` is the exception to all of this. It expires
quickly and is easier to send with the run itself through `--env`, which leaves the file alone.
