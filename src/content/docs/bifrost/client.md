---
title: Set up the client
description: Installing the bifrost client, getting your SSH key listed, pointing it at heimdall, and the commands you will use.
---

You need three things before the client does anything useful: the binary, an SSH key that
heimdall's operator has listed, and heimdall's address. Each is a one-off.

## Install it

The client is published as a release asset of the private `ELIXIR-NO/bifrost` repository, for
Linux and macOS on `amd64` and `arm64`. Download it with the [GitHub CLI](https://cli.github.com),
logged in as an account that can read that repository:

```bash
gh release download -R ELIXIR-NO/bifrost --clobber -O ~/.local/bin/bifrost -p "bifrost-$(uname -s | tr A-Z a-z)-$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')" && chmod +x ~/.local/bin/bifrost
```

The line assumes `~/.local/bin` exists and is on your `PATH`; create it first, or pick another
directory on your `PATH`. The same line updates it later. On a terminal, the client tells you after a command when it is
older than the heimdall it talked to.

## Get your key listed

heimdall accepts a request only when it is signed by a key in its list, and each key there carries
one role:

| Role | What it allows |
| --- | --- |
| `read` | `status`, `list`, `show`, `logs`, `version` |
| `deploy` | all of that, plus `run`, `up` and `unblock` |

A preview needs `deploy` too, since it takes staging down for the length of the run. Send your **public** key (`~/.ssh/id_ed25519.pub`, say) to the operator and
say which role you need. The name on your line in the list is what the deployment record shows as
the actor, whatever else a request claims.

The client finds the private half in one of two ways. If `ssh-agent` holds exactly one key, that
one is used with no flags at all. Otherwise name it with `--identity <file>` or
`BIFROST_IDENTITY`; when the agent holds that same key it signs through the agent, so a
passphrase-protected or hardware key works. Without an agent copy the file is read directly,
which works only for a key with no passphrase that group and others cannot read (`chmod 600`
does it). The client refuses any other.

`--identity` and `--url` are global flags, so they go **before** the command:

```bash
bifrost --identity ~/.ssh/id_ed25519 status
```

After the command they are an error for `run` and `up`, and silently ignored by the others.

## Point it at heimdall

Ask the operator for heimdall's address, then save it once:

```bash
bifrost use <heimdall address>
bifrost version
```

`use` writes the address to `~/.config/bifrost/config.yml` (under `XDG_CONFIG_HOME` when that is
set). `--url` and `BIFROST_URL` override the saved one, in that order. Only `https` is accepted,
except for an address on your own machine. `version` prints the client's build and, once the
address and key work, heimdall's on the line below it.

## The commands

```text
bifrost status                          every target: what runs, what waits, whether the queue is stopped
bifrost list [--target T] [--limit N]   recent deployments, newest first (20 by default)
bifrost show <id>                       one deployment: status, phase, actor, label, images with digests
bifrost logs [-f] <id>                  its log; -f follows a running one to its end
bifrost run <file> [--label L] [--quiet] [--env NAME]
                                        a preview, see "Preview a change"
bifrost up <file> [--label L] [--quiet] a deploy that stays, see "Deploy to staging"
bifrost unblock <target>                release a queue a failed deploy stopped
```

`run` and `up` print each step and the host's log as it is written, and exit `0` when the
deployment succeeded, `1` when it failed or when the target was not put back after it, and `2` on
anything else, such as a request heimdall never answered or `Ctrl-C`, which stops the watching and
leaves the deployment running. `--quiet` keeps the steps and drops the log. Output is coloured on a terminal; set
`NO_COLOR` to turn that off.

Deployment ids read `deploy-<target>-<label>-<attempt>`, for example
`deploy-fega-egadev-a1b2c3d-1`. Without `--label` the label is the time the client sent the
request, as `HHMMSS`.
