---
title: How bifrost works
description: The deployment system that puts FEGA-Norway's released images on egadev, its three parts, and the two kinds of deploy it runs.
---

bifrost is how FEGA-Norway's released images get onto the egadev staging host. It lives in its
own repository, `ELIXIR-NO/bifrost`, which is **private**: links to it from this site only work
for people the organisation has given access. These pages describe what a FEGA developer needs
from it, which is mostly the command-line client and the deploy files in this repository.

## The three parts

**heimdall** is the coordinator. It takes a deploy file, checks it, resolves every image to a
`sha256` digest, queues the deployment for its target and records what happened. **hermod** is the
agent on the host itself: it renders the compose file, refuses anything outside its policy, brings
the stack up with Podman, grades its health and, when the new stack does not come up healthy, puts
the previous one back. The third part is `bifrost`, the client you run on your own machine, and it
is the only thing that ever starts a deployment.

```mermaid
flowchart TB
    DEV(["Your machine<br/><i>bifrost run / bifrost up</i>"])
    HEIMDALL["heimdall<br/><i>checks the file, pins digests, queues</i>"]
    HERMOD["hermod on the egadev host<br/><i>renders, deploys, grades health</i>"]
    STACK[("The fega-egadev stack<br/><i>proxy, interceptor, postgres</i>")]
    ENV[("Env files on the host<br/><i>the secrets</i>")]

    DEV -->|"signed request carrying the deploy file"| HEIMDALL
    HEIMDALL -->|"pinned deploy"| HERMOD
    HERMOD --> STACK
    ENV -.->|"read when containers start"| STACK
```

Every request the client sends is signed with your SSH key, and heimdall only accepts keys its
operator has listed. There is no token to share and no web dashboard; reading the state of a
target is a client command too. [Set up the client](../client/) covers getting a key listed.

## The deploy file is the desired state

A target's desired state is a file in this repository's `.deploy/` directory. egadev has two:

| File | Sent with | What it does |
| --- | --- | --- |
| `.deploy/fega-egadev.yml` | `bifrost up` | The staging stack. It replaces what runs and stays. |
| `.deploy/fega-egadev-e2e.yml` | `bifrost run` | A preview. It declares `ephemeral: true`, runs the e2e image against itself and then always puts staging back. |

Each file has an `images` map and an inline `compose` file. A service names its image only as a
`${VAR}` from that map, never as a literal, which is what lets heimdall check the registry and pin
the digest for every service whether or not the author thought about it. Two more names are filled
in by hermod: `${STACK_PATH}`, the directory holding this deploy's env files and mounts, and
`${SHARED_PATH}`, a directory both kinds of deploy may read. Any other `${...}` in the compose text
fails validation.

The files are public, so secrets never go in them. Services read secrets from env files on the
host that `env_file:` points at, and [Secrets on the host](../secrets/) explains why each kind of
deploy has its own copy of those files.

## Staging and preview

`bifrost up .deploy/fega-egadev.yml` is a deploy that stays. hermod pulls the images, brings the
current stack down, brings the new one up and waits for it to grade healthy; if it does not, the
previous stack comes back and the deploy is recorded as failed.

`bifrost run .deploy/fega-egadev-e2e.yml` is a preview of a change. It takes staging down,
brings the preview stack up, grades it, runs the e2e image once against it, and restores staging
whatever the outcome. The preview never becomes what the target runs. Staging is away for the
whole run, which has taken two to three minutes in practice, so anyone using egadev at that moment
loses it briefly. The client refuses to mix them up: `run` only takes a file that declares
`ephemeral: true` and `up` only one that does not.

[Preview a change](../preview/) and [Deploy to staging](../staging/) walk through each.

:::caution[A merge deploys nothing]
Nothing watches the repository. heimdall holds no GitHub credentials and reads no repository, so
merging a pull request, even one that changes `.deploy/fega-egadev.yml`, leaves egadev exactly as
it was. After such a merge, someone with a `deploy` key runs `bifrost up`.

`.deploy/README.md` on `main` still describes an older bifrost that polled the repository and
deployed on merge. That behaviour was removed; until the README is updated, trust this page.
:::

## One at a time per target

heimdall runs one deployment per target and queues the rest. A staging deploy that fails after
reaching the host **stops the queue**: further `bifrost up` calls for that target are refused
until someone looks at the failure and runs `bifrost unblock fega-egadev`. Previews are still
admitted while the queue is stopped, and a failed preview does not stop it, because its failure
belongs to the change being tried rather than to the target. The exception is a preview whose
restore failed, which stops the queue and needs a person.
