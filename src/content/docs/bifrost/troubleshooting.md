---
title: When a run fails
description: The bifrost and e2e errors seen on egadev so far, what each one means and where to look first.
---

Start with the last two lines of the run. `the target was put back` means staging is running again
and you can take your time; no note about the target at all means the run was refused before
staging came down. The line under `FAILED` is the reason hermod or heimdall gave, and
`bifrost logs <id>` has the rest, including everything the e2e runner printed.

## `parsing upload response: invalid character 'I'`

```text
parsing upload response: invalid character 'I' looking for beginning of value
```

The e2e runner failed its first stage, the upload through the proxy, because the proxy answered
with a `500` and plain text where the runner expected JSON. The text was `Invalid JWT token`, and
the `I` is its first letter.

Despite the wording, the token you sent is rarely the problem. Before an upload, the proxy
exchanges its own TSD access key for a TSD token. When TSD refuses that exchange, the proxy's TSD
client keeps going without a token, then fails while reading the token it never got and reports
that as `Invalid JWT token`. The proxy logs that error with a stack trace but not the status TSD
answered with, so its log tells you the exchange failed and leaves out why.

The first suspect is the preview tree's copy of `TSD_ACCESS_KEY`. Ask whoever has host access to
check that `stacks/fega-egadev-e2e/proxy/.env` and `stacks/fega-egadev/proxy/.env` carry the same
key. A key rotated in one tree only produced exactly this error for about a day in early December
2026; [Secrets on the host](../secrets/) has the story and the checklist. If the two match, the key
itself or TSD's side of the exchange is the next suspect, which is a question for TSD.

## The token is refused before anything starts

```text
e2e token E2E_TESTS_LSAAI_TOKEN expired at <time>; the run needs it to live for another <duration>
```

hermod checks the LS-AAI token before it takes staging down, so this run never touched the host.
`expires at` rather than `expired at` means the token is still valid but would lapse before the
run could finish: the duration covers starting the stack, the health grade and the e2e timeout. Get a fresh one and pass it with `--env`, as in
[Preview a change](../preview/). Without `--env`, the run uses the copy stored on the host, which
is the one that has expired.

Related refusals from the same check say the token `is not a JWT` (a paste that picked up extra
characters, or the wrong token entirely) or that `no e2e env file sets it`.

## `--env E2E_TESTS_LSAAI_TOKEN: that variable is not set in this shell`

The client reads the value from its own environment. Either the `read` and `export` happened in
another terminal, or the variable was set without `export`, so the client never inherited it.

## `queue stopped for target fega-egadev due to previous failure ...`

A staging deploy failed after reaching the host and nobody has released the queue since. Read the
log of the deployment the message names, fix the cause, then `bifrost unblock fega-egadev` and try
again. [Deploy to staging](../staging/#when-it-fails) has more. Previews are not affected.

## `THE TARGET WAS NOT PUT BACK and needs a person`

The restore after a failure did not bring staging back up, so egadev is down. Tell the operator
straight away and do not start another run on top of it. The queue is stopped, so a further `up`
is refused until someone has looked.

## `heimdall refused the request (401)`

The client lists the usual causes in the message itself: your key is not in heimdall's list, the
address you saved is not the one heimdall expects callers to use, your clock is more than two
minutes off, or the deploy file is over heimdall's size limit. A `403` means your key has the `read` role and the command needs `deploy`. Both are
for the operator.

## Smaller refusals from the client

These stop before any request is sent.

| Message starts with | Fix |
| --- | --- |
| `... does not declare ephemeral: true, so it would stay` | You gave `run` the staging file. Use `.deploy/fega-egadev-e2e.yml`, or `up` if you meant to deploy. |
| `... declares ephemeral: true, so it would not stay` | The reverse: `up` was given the preview file. |
| `label "...": at most 7 letters, digits, dots, dashes or underscores` | Shorten the label. |
| `--env takes a name only, not NAME=VALUE` | Export the variable and pass only its name. |
| `no key to sign with` | Load a key into `ssh-agent`, or pass `--identity`. |
| `ssh-agent holds several keys` | Name the one heimdall knows with `--identity` or `BIFROST_IDENTITY`. |

One warning comes later, after heimdall has already accepted the run:
`bifrost: this heimdall is older than --env and ignored it`. The run carries on with the token
stored on the host instead of yours, so expect it to be refused if that copy has expired, and ask
the operator about upgrading heimdall.
