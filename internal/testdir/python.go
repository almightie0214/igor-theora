package testdir

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/fileio"
)

const privateTempScript = `import os, sys, tempfile
import _winapi
from pathlib import Path
root = os.environ['TEMP']
assert root == os.environ['TMP'] == tempfile.gettempdir()
with tempfile.TemporaryDirectory() as d:
    assert os.path.dirname(d) == root
    Path(d, 'note').write_text('temporary')
assert not os.path.exists(d)
probe = 'repo_owner_check'
try:
    os.mkdir(probe)
except PermissionError as e:
    assert e.winerror == 5
else:
    WRITE_DAC = 0x40000
    FILE_FLAG_BACKUP_SEMANTICS = 0x02000000  # Open a directory handle.
    try:
        handle = _winapi.CreateFile(probe, WRITE_DAC, 7, 0, _winapi.OPEN_EXISTING,
                                    FILE_FLAG_BACKUP_SEMANTICS, 0)
    except PermissionError as e:
        assert e.winerror == 5
    else:
        _winapi.CloseHandle(handle)
        try:
            import subprocess
            icacls = os.path.join(os.environ['SystemRoot'], 'System32', 'icacls.exe')
            acl = '\n'.join(subprocess.run([icacls, path], stdout=subprocess.PIPE,
                                          stderr=subprocess.STDOUT, encoding='oem',
                                          errors='replace', timeout=5).stdout
                            for path in ('.', probe))
        except Exception as e:
            acl = f'icacls failed: {e}'
        raise AssertionError(f'repository owner obtained WRITE_DAC\n{acl}')
    finally:
        os.rmdir(probe)
try:
    os.listdir(root)
except PermissionError as e:
    assert e.winerror == 5
else:
    raise AssertionError('private root was listable')
priv = os.path.join(root, 'priv')
os.mkdir(priv, 0o700)
note = Path(priv, 'leftover')
note.write_text('for reset')
assert note.read_text() == 'for reset'
print(sys.version, 'private temp ready', root)
`

// PrivateTempCommand runs a minimal copy of Windows Python and leaves a private directory for reset.
func PrivateTempCommand(t *testing.T, profile, repo string) string {
	t.Helper()
	out, err := exec.Command("uv", "python", "find", "--managed-python", "--no-python-downloads", ">=3.12.4").CombinedOutput()
	if err != nil {
		t.Fatalf("installed uv Python: %v: %s", err, out)
	}
	src := filepath.Dir(strings.TrimSpace(string(out)))
	dst := filepath.Join(profile, "AppData", "Roaming", "uv", "python", "fixture")
	if err := fileio.EnsurePrivateDirectory(filepath.Dir(dst)); err != nil {
		t.Fatal(err)
	}
	for _, pattern := range []string{"python.exe", "python*.dll", "vcruntime*.dll", "Lib/*.py", "Lib/encodings/*.py", "Lib/collections/*.py", "Lib/re/*.py", "Lib/pathlib/*.py", "Lib/urllib/*.py"} {
		paths, err := filepath.Glob(filepath.Join(src, pattern))
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range paths {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			rel, err := filepath.Rel(src, path)
			if err != nil {
				t.Fatal(err)
			}
			Write(t, filepath.Join(dst, rel), string(data))
		}
	}
	Write(t, filepath.Join(repo, "private_temp.py"), privateTempScript)
	return `"` + filepath.ToSlash(filepath.Join(dst, "python.exe")) + `" -I -B -S private_temp.py`
}
