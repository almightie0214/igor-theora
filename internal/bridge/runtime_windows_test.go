//go:build windows

package bridge

import "testing"

func TestSQLiteDSNPreservesWindowsDriveAndUNCPaths(t *testing.T) {
	tests := []struct {
		name         string
		databasePath string
		want         string
	}{
		{
			name:         "drive",
			databasePath: `C:\data path\literal?#\bridge.sqlite3`,
			want:         "file:///C:/data%20path/literal%3F%23/bridge.sqlite3",
		},
		{
			name:         "UNC",
			databasePath: `\\server\share\data path\literal?#\bridge.sqlite3`,
			want:         "file:////server/share/data%20path/literal%3F%23/bridge.sqlite3",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := sqliteDSN(test.databasePath); got != test.want {
				t.Fatalf("sqliteDSN(%q) = %q, want %q", test.databasePath, got, test.want)
			}
		})
	}
}
