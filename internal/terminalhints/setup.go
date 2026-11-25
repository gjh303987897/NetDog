package terminalhints

// Setup returns a script for the interactive shell. The UI lets the user
// copy it to the machine where their shell runs, including over SSH.
func Setup(shell string) string {
	switch shell {
	case "bash":
		return bashSetup
	case "zsh":
		return zshSetup
	case "fish":
		return fishSetup
	case "powershell":
		return powerShellSetup
	default:
		return ""
	}
}

// Percent-encode the path byte by byte so Unicode, literal percent signs and
// control bytes in directory names cannot alter the terminal sequence.
const posixDirectorySetup = `  __netdog_report_directory() {
    local LC_ALL=C
    local directory char byte i
    case "$PWD" in
      *[!a-zA-Z0-9._~/-]*)
        directory=''
        for ((i=0; i<${#PWD}; i++)); do
          char="${PWD:$i:1}"
          case "$char" in
            [a-zA-Z0-9._~/-]) directory+="$char" ;;
            *) printf -v byte '%%%02X' "'$char"; directory+="$byte" ;;
          esac
        done ;;
      *) directory="$PWD" ;;
    esac
    printf '\033]7;file://%s\007' "$directory"
  }
`

const bashSetup = `if [[ $- == *i* && ${BASH_VERSINFO[0]} -ge 5 && -z ${__netdog_shell_marks-} ]]; then
  __netdog_shell_marks=1
` + posixDirectorySetup + `
  __netdog_command_done() {
    local code=$?
    printf '\033]133;D;%d\007\033]777;notify;netdog.command;D;%d\007' "$code" "$code"
    __netdog_report_directory
    printf '\033]133;A\007\033]777;notify;netdog.command;A\007'
    return "$code"
  }
  PS0="${PS0-}"$'\033]133;C\007\033]777;notify;netdog.command;C\007'
  if [[ $(declare -p PROMPT_COMMAND 2>/dev/null) == 'declare -a '* ]]; then
    PROMPT_COMMAND=(__netdog_command_done "${PROMPT_COMMAND[@]}")
  else
    PROMPT_COMMAND="__netdog_command_done${PROMPT_COMMAND:+;$PROMPT_COMMAND}"
  fi
fi
`

const zshSetup = `if [[ -o interactive && -z ${__netdog_shell_marks-} ]]; then
  typeset -g __netdog_shell_marks=1
  autoload -Uz add-zsh-hook
` + posixDirectorySetup + `
  __netdog_command_start() {
    printf '\033]133;C\007\033]777;notify;netdog.command;C\007'
  }
  __netdog_command_done() {
    local code=$?
    printf '\033]133;D;%d\007\033]777;notify;netdog.command;D;%d\007' "$code" "$code"
    __netdog_report_directory
    printf '\033]133;A\007\033]777;notify;netdog.command;A\007'
  }
  add-zsh-hook preexec __netdog_command_start
  add-zsh-hook precmd __netdog_command_done
fi
`

const fishSetup = `if status is-interactive; and not functions -q __netdog_command_start
    function __netdog_command_start --on-event fish_preexec
        printf '\e]133;C\a\e]777;notify;netdog.command;C\a'
    end
    function __netdog_command_done --on-event fish_postexec
        set -l code $status
        printf '\e]133;D;%d\a\e]777;notify;netdog.command;D;%d\a' $code $code
    end
    function __netdog_prompt --on-event fish_prompt
        set -l directory (string escape --style=url -- "$PWD" | string replace -ra '%2[Ff]' '/')
        printf '\e]7;file://%s\a' "$directory"
        printf '\e]133;A\a\e]777;notify;netdog.command;A\a'
    end
end
`

// PowerShell reports the pipeline's success via $?. It leaves LASTEXITCODE
// intact because a native exit code can be stale after a PowerShell cmdlet.
const powerShellSetup = `if ((Get-Module PSReadLine) -and !(Get-Variable -Name NetDogReadLine -Scope Global -ErrorAction Ignore)) {
    $global:NetDogReadLine = $function:PSConsoleHostReadLine
    $global:NetDogPrompt = $function:prompt
    $global:NetDogCommandPending = $false
    function global:PSConsoleHostReadLine {
        [Console]::Write("$([char]27)]777;notify;netdog.command;A$([char]7)")
        $line = & $global:NetDogReadLine
        if (![string]::IsNullOrWhiteSpace($line)) {
            $global:NetDogCommandPending = $true
            [Console]::Write("$([char]27)]777;notify;netdog.command;C$([char]7)")
        }
        $line
    }
    function global:prompt {
        $ok = $?
        $esc = [char]27
        $bell = [char]7
        if ($global:NetDogCommandPending) {
            $global:NetDogCommandPending = $false
            $result = if ($ok) { 'ok' } else { 'failed' }
            [Console]::Write("${esc}]777;notify;netdog.command;D;$result$bell")
        }
        if ($PWD.Provider.Name -eq 'FileSystem') {
            $directory = $PWD.ProviderPath
            if ([IO.Path]::DirectorySeparatorChar -eq '\') { $directory = $directory.Replace('\', '/') }
            $directory = [uri]::EscapeDataString($directory).Replace('%2F', '/').Replace('%3A', ':')
            if (!$directory.StartsWith('/')) { $directory = '/' + $directory }
            [Console]::Write("${esc}]7;file://$directory$bell")
        }
        # Restore $? for prompt themes. Ignore keeps $Error and output intact.
        if (!$ok) { Microsoft.PowerShell.Utility\Write-Error 'NetDog prompt status' -ErrorAction Ignore }
        $global:NetDogPrompt.Invoke()
    }
}
`
