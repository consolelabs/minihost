# Security policy

## Report a vulnerability

Report it privately with GitHub's private vulnerability reporting: https://github.com/consolelabs/minihost/security/advisories/new

Do not put the details in a public issue, a pull request or a discussion. If you cannot use the form, open an issue titled "Security" with no details, and a maintainer opens a private channel.

A useful report has the version (`minihost version`, or the page About), your macOS version, what you did, what you expected and what happened. Take names, addresses and passwords of your home out first.

## What to expect

- Only the latest release gets security fixes. Update first, then look if the problem is still there.
- A maintainer reads each report and answers in the advisory. This is a small project, so the first answer can take a few days.
- We fix a vulnerability in private, release the fix, then publish the advisory, with your name if you want that. Please give us time for this before you share the details.

## Scope

In scope: the app, the command line tool `minihost`, its server for AI agents, the starter, and the scripts that build a release. We most want to hear about a way to:

- make Mini Host change a Mac without a person who confirmed it;
- get a password, a token or the environment of a job into its output, its files or an answer to an agent;
- let an agent read more than the switches on "For AI agents" allow;
- send data from the home to someone else.

Out of scope: problems in macOS, Homebrew, Tailscale or another tool that Mini Host only calls, and builds that you changed.
