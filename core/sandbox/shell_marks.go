package sandbox

import "strings"

// A shell marks its prompt and its commands with OSC 133 as it prints, so the screen knows where each
// command begins and ends and how it ended: A before the prompt, B where the words are typed, C before
// the output, with the command itself where the shell tells it, and D after it, with the exit code
// and, where the shell knows, the milliseconds it took. Nothing is written to a file, and a profile that sets the same
// things itself wins: the marks are missing then and the shell is as it was.

// bashMarks goes in the environment. It runs before every prompt and keeps out of what the shell starts.
var bashMarks = []string{
	`PROMPT_COMMAND=__theora=$?; export -n PROMPT_COMMAND PS0; case $PS1 in *'133;B'*) ;; *) ` +
		`PS1='\[\e]133;A\a\]'$PS1'\[\e]133;B\a\]' PS2=$PS2'\[\e]133;B\a\]' ;; esac; printf '\e]133;D;%s\a' "$__theora"`,
	`PS0=\e]133;C\a`,
}

// powershellMarks is run after the person's profile. It wraps the prompt and the reading of a line that the profile left.
// A number is of the program that failed: a command of PowerShell's own that failed has none and counts as 1.
var powershellMarks = strings.Join(strings.Fields(`
if ($ExecutionContext.SessionState.LanguageMode -eq 'FullLanguage') {
  $global:__theora = @{ prompt = $function:prompt; read = $function:PSConsoleHostReadLine; ran = $false; error = $null };
  function global:prompt {
    $ok = $?; $code = $global:LASTEXITCODE; Set-StrictMode -Off;
    $t = $global:__theora; $mark = [string][char]27 + ']133;'; $end = [string][char]7; $done = '';
    if ($t.ran) {
      $t.ran = $false; $last = Get-History -Count 1; $ms = '';
      if ($last) { $ms = [int64]($last.EndExecutionTime - $last.StartExecutionTime).TotalMilliseconds };
      $exit = if ($ok) { 0 } elseif ($code -and [object]::ReferenceEquals($t.error, $global:Error[0])) { $code } else { 1 };
      $done = $mark + 'D;' + $exit + ';' + $ms + $end
    };
    if (-not $ok) { Write-Error 'failed' -ErrorAction Ignore };
    $done + $mark + 'A' + $end + (& $t.prompt) + $mark + 'B' + $end
  };
  if ($global:__theora.read) {
    function global:PSConsoleHostReadLine {
      $line = & $global:__theora.read; Set-StrictMode -Off;
      if ($line -and $line.Trim()) {
        $t = $global:__theora; $t.ran = $true; $t.error = $global:Error[0];
        $told = try { ';cmdline_url=' + [uri]::EscapeDataString($line) } catch { '' };
        [Console]::Write([string][char]27 + ']133;C' + $told + [char]7)
      };
      $line
    }
  }
}`), " ")
