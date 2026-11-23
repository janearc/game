# priority in a machine lane

`game lane --priority QUEUE -- COMMAND [ARGS...]` asks the operator to
approve one request with their SSH key. Game shows the lane, directory and
exact command before the signing prompt. The approval belongs to that one
queue ticket; it does not make future commands priority work.

The command is also visible in the queue while it runs, so pass secrets by a
mechanism other than command arguments.

The next available lane goes to an approved priority request ahead of ordinary
waiters. Work already running is not stopped.

When both kinds are waiting,
Game alternates priority and ordinary admissions so a stream of priority
requests cannot indefinitely starve other work. Jobs within each kind keep
their arrival order.

For example, to run a configured draw while holding a priority GPU lane:

```sh
game lane --priority gpu -- game run draw -- scene.yml
```

The command owns that lane until it exits. Game processes it starts can use
the held lane in the usual way. Pick the lane your command actually needs.
Ordinary `game lane`, `game test`, and other unsigned work continue to use the
ordinary queue when priority is not configured.

## one-time trust setup

Priority has its own machine policy in `~/.config/game/priority-signers`.
It contains exactly one trusted principal and Ed25519 public key in
OpenSSH allowed-signers format, for example:

```text
janemichelle ssh-ed25519 AAAA...public-key...
```

The file must belong to you and must not be writable by group or others. It
contains a public key, never a private key. It is separate from the signers
trusted for build signatures, and from any repository's Git config.

If your global Git signing key is an inline Ed25519 public key, this creates
the policy from that key once. Replace `janemichelle` with the principal you
want to use. The command refuses to overwrite an existing policy:

```sh
(
  set -eu
  umask 077
  game_priority_key=$(git config --global --get user.signingkey)
  case "$game_priority_key" in
    key::ssh-ed25519\ *) game_priority_key=${game_priority_key#key::} ;;
    ssh-ed25519\ *) ;;
    *) printf '%s\n' 'Git signing key is not an inline Ed25519 public key' >&2; exit 1 ;;
  esac
  mkdir -p "$HOME/.config/game"
  set -C
  printf 'janemichelle %s\n' "$game_priority_key" > "$HOME/.config/game/priority-signers"
)
```

If Git names a key file instead, put its **public** `ssh-ed25519` line after
the principal in the policy. Load the matching private key into your SSH agent.
With 1Password, configure the key to require your approval on each use; Game
cannot determine whether the agent itself requires Touch ID or a password.

Changing or removing the priority policy stops new priority approvals. Missing
or invalid priority policy does not stop ordinary work.

## how far this guarantee goes

Priority is cooperative. Every waiting Game process must support the priority
protocol; an older waiting process is refused when visible, but an older
process can join later and does not obey the new admission lock.

Drain or
upgrade older waiters before relying on the order. The protocol never
interrupts a running job.

Game verifies a fresh, short-lived SSH signature bound to the queue, lane,
ticket and requested command. A signed Git commit alone is not a priority
ticket: other agents can reuse that commit. The command digest does not attest
to the executable's bytes, its environment, or what mutable files contain.

Game keeps small spent-approval markers in the queue's cache so an old approval
cannot be reused; they contain request hashes, not the command or private key.

Processes running as the same OS user can generally edit that user's policy
and queue files, and may share access to its SSH agent. The queue lock and
signed ticket coordinate cooperating processes; they are not an isolation
boundary against a malicious process with those privileges.

Enforcing that
boundary requires a separately protected scheduler and signing authority.
