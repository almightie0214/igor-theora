package theora

import (
	"html/template"
	"io"

	"github.com/almightie0214/igor-theora/core/lang"
)

// The console itself is not available until login. A navigation can lose its cookie even when the next read has it.
// Keep the one automatic reload on this history entry, without changing the address or persisting a login.
var checkPage = template.Must(template.New("login").Parse(`<!doctype html>
<html lang="{{.Language}}"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{.Title}}</title><style>body{font:1rem/1.6 system-ui;margin:10vh auto;padding:1rem;max-width:32rem}button{font:inherit;padding:.4rem 1rem}</style>
<main><h1>{{.Heading}}</h1><p id="message" role="alert">{{.Help}}</p><button type="button" hidden>{{.Retry}}</button></main>
<script>
const message = document.querySelector('#message'), retry = document.querySelector('button');
const help = message.textContent, checking = {{.Checking}}, failed = {{.Failed}};
async function check() {
  retry.hidden = true;
  message.textContent = checking;
  try {
    const response = await fetch('/api/health', {cache:'no-store', redirect:'error', signal:AbortSignal.timeout(15000)});
    const data = await response.json().catch(() => null);
    if (response.ok && typeof data?.ok === 'boolean') {
      history.replaceState({...history.state, checkedLogin:true}, '');
      location.reload();
      return;
    }
    if (response.status === 401) message.textContent = data?.error || help;
    else if (response.status === 403 && data?.error) message.textContent = data.error;
    else message.textContent = failed + ' · HTTP ' + response.status;
  } catch (err) { message.textContent = failed + ' · ' + err.message; }
  retry.hidden = false;
}
retry.onclick = check;
function visible() {
  if (document.hidden) return;
  document.removeEventListener('visibilitychange', visible);
  check();
}
if (history.state?.checkedLogin) retry.hidden = false;
else if (document.hidden) {
  message.textContent = checking;
  document.addEventListener('visibilitychange', visible);
} else visible();
</script></html>`))

func loginPage(w io.Writer, help error) {
	// The response status is already written; a disconnected browser cannot receive an error page either.
	_ = checkPage.Execute(w, map[string]string{
		"Language": string(lang.Current()),
		"Title":    lang.Say("콘솔 연결"),
		"Heading":  lang.Say("연결"),
		"Help":     help.Error(),
		"Retry":    lang.Say("다시 확인"),
		"Checking": lang.Say("로그인을 다시 확인하고 있습니다."),
		"Failed":   lang.Say("연결 실패"),
	})
}
