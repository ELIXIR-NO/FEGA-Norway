---
title: Deploy to staging
description: Putting a merged change to .deploy/fega-egadev.yml on egadev with bifrost up, and keeping the host in line with main.
---

Staging changes in two steps, and the second one is easy to forget. A pull request changes
`.deploy/fega-egadev.yml` on `main`, usually one tag under `images:`. Then, after the merge,
someone with a `deploy` key runs `bifrost up` from an up-to-date checkout of `main`. The merge on
its own changes nothing on egadev.

## Deploy it

```bash
git switch main && git pull
bifrost up .deploy/fega-egadev.yml --label "$(git rev-parse HEAD | cut -c1-7)"
```

Any label of up to seven characters works, but the first seven characters of the commit hash fit
exactly and make the deployment id say which state of `main` went out. (`git rev-parse --short=7`
can print more than seven when seven are ambiguous, and the client refuses the longer label.) The run ends with `DEPLOYED in N s` and exit
code `0`, or `FAILED at <phase>` with the reason underneath and exit code `1`.

The images have to exist before you deploy. heimdall resolves every tag to a digest at the
registry first, and a tag the release job has not pushed yet fails the deploy there, before
anything reaches the host.

## When it fails

hermod brings the previous stack back, so staging keeps running what it ran before. The failure
also **stops the queue** for `fega-egadev`: the next `bifrost up` is refused with

```text
queue stopped for target fega-egadev due to previous failure <id>. Unblock it once the cause is fixed: bifrost unblock fega-egadev
```

Read `bifrost logs <id>`, fix the cause in a new pull request, and only then run
`bifrost unblock fega-egadev` followed by the `up` again. Previews keep running while the queue is
stopped, which is handy, since one of them is the obvious way to check the fix first.

A failure that never reached the host, such as an image tag that does not resolve, does not stop
the queue.

## main is the source of truth

`bifrost up` deploys whatever file you hand it. It reads the file from your disk and has no idea
whether that file is on `main`, on a branch, or edited a minute ago, so a key with the `deploy`
role can deploy any file that passes validation. The convention that keeps this sane is that staging runs what
`.deploy/fega-egadev.yml` on `main` says, and nothing else stays up for long.

To see what the host actually runs:

```bash
bifrost status                    # the LAST SUCCESS column has the deployment id
bifrost show <that id>            # its images, each with the digest it was pinned to
```

If that differs from `main`, do not fix it with another `up` of a local file. Open a pull request
that makes `main` say what staging should run, whether that means bumping the file to match the
host or the host back to the file, and deploy from `main` once it merges.
