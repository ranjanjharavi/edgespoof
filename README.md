# edgespoof

Find CDN edge IPs. Pin domains in `/etc/hosts`. Switch to Akamai staging when needed.

## Need

- macOS or Linux
- Go 1.22+
- `dig` in `$PATH` (`dnsutils` or `bind-tools`)
- `sudo` for changes to `/etc/hosts`

## Build

```zsh
go build -ldflags="-s -w" -o edgespoof ./cmd/edgespoof
sudo install -m 0755 edgespoof /usr/local/bin/edgespoof
```

## Test

```zsh
go test -race ./...
```

## Use

```zsh
# Check IPs. Change nothing
edgespoof resolve example.com
edgespoof resolve example.com -s

# Pin edge IPs
sudo edgespoof set example.com

# Pin staging IPs
sudo edgespoof set example.com -s

# Pin given IPs. No DNS lookup
sudo edgespoof set example.com --ip 203.0.113.10

# Same as --ip 127.0.0.1 --ip ::1
sudo edgespoof set myapp.test --local

# Re-resolve all pins. Each keeps its mode
sudo edgespoof refresh

# Show pinned domains. UPDATED in local time
edgespoof list

# Remove one domain
sudo edgespoof unset example.com

# Remove all edgespoof entries
sudo edgespoof clear

# Shell prompt token: [SPOOF:2]. Empty when none
edgespoof status

# Print zsh completion script
edgespoof completion zsh

# Show help
edgespoof help

# Show build version
edgespoof version
```

Replace `example.com` with the target domain.

## Domains

- One domain for `resolve`, `set`, or `unset`.
- Names become lowercase. One trailing dot gets removed.
- Labels allow letters, digits, and `-`. No `-` at label start or end.
- Labels up to 63 characters. Names up to 253.
- Empty names and empty labels fail.
- Unicode names need punycode (`xn--...`).
- Extra arguments and unknown flags fail.
- Aliases: `rm` for `unset`, `ls` for `list`, `--version` for `version`.

## Flags

Use with `resolve` or `set`, before or after the domain.

- `-s`, `--staging`: use Akamai staging for supported CDN CNAMEs.
  - Edge hostnames: `edgekey.net`, `edgesuite.net`, `akamaized.net`. Rewrite: `-staging` before the final `.net`.
  - Map hostnames: `akamaiedge.net`, `akamai.net`. Used when the chain has no edge hostname.
  - First matching CNAME in the chain wins.
- `--v4-only`: use IPv4 only. Default: IPv4 + IPv6.
- `--ip <addr>`: `set` only. Pin this address. No DNS lookup, no `dig` needed. One IPv4 and one IPv6 at most. Not with `-s` or `--v4-only`.
- `--local`: `set` only. Same as `--ip 127.0.0.1 --ip ::1`. Not with `--ip`, `-s`, or `--v4-only`.

## Refresh

- Only entries inside the edgespoof block. Other lines (`localhost`, hand-written entries) stay untouched.
- Lines added by hand inside the block count as pins. Keep hand-written entries outside the markers, or use `set --ip`.
- Each pin keeps its mode: edge or staging. `--v4-only` pins stay IPv4 only.
- Manual pins (`--ip`, `--local`) stay as is. Nothing to re-resolve.
- A pinned IP still in the DNS answer set stays. Answer order alone changes nothing.
- Failed or partial lookups keep the current pin. Exit status `1`.
- No changes means no write and no DNS cache flush.

## DNS lookups

- `dig` gets 2 tries, 2s each. Hard stop at 5s per record type.
- One failed address family prints a warning. The other family still shows and pins.

## Output

- Colors only on terminals. Checked per stream (stdout, stderr).
- `NO_COLOR=1` turns colors off.

## Completion

Zsh only. Completes commands, flags, and pinned domains for `unset` and `rm`.

```zsh
# ~/.zshrc, after compinit
source <(edgespoof completion zsh)

# Or a file in $fpath. Add ~/.zfunc to fpath before compinit
edgespoof completion zsh > ~/.zfunc/_edgespoof
```

- Pinned domains come from the hidden `__domains` command. One domain per line.
- Works after `sudo` too. Reading the hosts file needs no root.
- An exported `EDGESPOOF_HOSTS_PATH` applies.

## Hosts file notes

- Entries live between `# --- EDGESPOOF START ---` and `# --- EDGESPOOF END ---`.
- Edge target, mode (`edge`, `staging`, `manual`), timestamp, and `v4only` live in inline comments. `v4only=true` shows only on `--v4-only` pins.
- Broken block markers stop reads and writes. Unmanaged text stays intact.
- `set` warns on lines outside the block that map the same domain. Those lines may win over the pin. Aliases count.
- A missing final newline gets added before the block. It stays after the block goes.
- Writes use a synced temporary file and atomic rename. Bind mounts may need a direct write.
- Writes keep the hosts file mode.
- Concurrent writes use `<hosts path>.edgespoof.lock`. Keep this lock file.
- System hosts changes attempt a DNS cache flush on macOS and Linux. Failures print a warning.
- Custom hosts files skip OS cache flushing.
- Flush warnings leave hosts changes saved. Exit status stays `0`.

## Use another hosts file

Set `EDGESPOOF_HOSTS_PATH` to an existing writable file. No `sudo` needed.

```zsh
EDGESPOOF_HOSTS_PATH=/tmp/hosts edgespoof list
```
