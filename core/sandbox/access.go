package sandbox

import (
	"fmt"
	"os"
)

// AccessDenied is issued only for the fork's write-DAC diagnostic.
type AccessDenied struct {
	path, owner string
	folder      os.FileInfo
}

func (d *AccessDenied) Path() string { return d.path }
func (d *AccessDenied) Error() string {
	return fmt.Sprintf("이 폴더의 권한 목록을 바꿀 권리(권한 변경)가 없어 샌드박스가 쓸 수 없음: %s · 소유자: %s · 버튼을 누르면 관리자 승인 한 번으로 이 계정에 권리를 줌", d.path, d.owner)
}
