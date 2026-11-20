#compdef edgespoof

# Zsh completion for edgespoof. Pinned domains come from the hidden __domains command

_edgespoof() {
  local program=$words[1]
  local -a commands expl domains
  commands=(
    'resolve:Dry-run CNAME and IP resolution'
    'set:Pin domain to edge, staging, or given IPs'
    'unset:Remove domain from hosts file'
    'refresh:Re-resolve all pinned domains'
    'list:List pinned domains'
    'status:Print compact status for shell prompts'
    'clear:Remove all edgespoof entries'
    'doctor:Check hosts file for problems'
    'completion:Print shell completion script'
    'help:Show help'
    'version:Print build version'
  )

  if (( CURRENT == 2 )); then
    _describe -t commands 'edgespoof command' commands
    return
  fi

  # Subcommand becomes words[1]. _arguments then sees only its own arguments
  shift words
  (( CURRENT-- ))

  case $words[1] in
    resolve)
      _arguments \
        '(-s --staging)'{-s,--staging}'[use Akamai staging]' \
        '--v4-only[resolve IPv4 only]' \
        '1:domain: '
      ;;
    set)
      _arguments \
        '(-s --staging --ip --local)'{-s,--staging}'[use Akamai staging]' \
        '(--v4-only --ip --local)--v4-only[resolve IPv4 only]' \
        '(-s --staging --v4-only --local)*--ip[pin this address. No DNS lookup]:address: ' \
        '(-s --staging --v4-only --ip --local)--local[pin to 127.0.0.1 and ::1]' \
        '1:domain: '
      ;;
    unset|rm)
      (( CURRENT == 2 )) || return 1
      # Program runs as typed: relative paths and ~ work
      domains=($(_call_program domains $program __domains 2>/dev/null))
      _wanted domains expl 'pinned domain' compadd -a domains
      ;;
    completion)
      _arguments '1:shell:(zsh)'
      ;;
    *)
      _message 'no more arguments'
      ;;
  esac
}

# Autoload from $fpath runs this file as _edgespoof. Source only registers it
if [[ $funcstack[1] == _edgespoof ]]; then
  _edgespoof "$@"
else
  compdef _edgespoof edgespoof
fi
