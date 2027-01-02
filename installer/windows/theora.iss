[Setup]
AppId=Theora.Desktop
AppName=Theora
AppVersion={#Version}
VersionInfoVersion={#Version}.0
DefaultDirName={localappdata}\Programs\Theora
UsePreviousAppDir=no
DisableDirPage=yes
DisableProgramGroupPage=yes
DisableReadyPage=yes
PrivilegesRequired=lowest
; Everything started here inherits this guard, the app that an update opens too. Programs could then not pass a folder
; link that a person without administrator rights made, as uv and Scoop do. Setup itself has only the rights of that person.
RedirectionGuard=no
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0.17763
CloseApplications=no
RestartApplications=no
UninstallDisplayIcon={app}\bin\theora-app.exe
UninstallFilesDir={app}\setup
OutputDir={#Payload}
OutputBaseFilename=Theora-{#Version}-x64
WizardStyle=modern
WizardSizePercent=125,135
Compression=lzma2/fast
SolidCompression=no
ShowLanguageDialog=no
SetupMutex=Theora.Desktop.Setup

[Languages]
; The first serves a Windows language that has none here. The names are the ones the app uses.
Name: en; MessagesFile: compiler:Default.isl; InfoBeforeFile: NOTICE.en.txt
Name: ko; MessagesFile: compiler:Languages\Korean.isl; InfoBeforeFile: NOTICE.txt
Name: ja; MessagesFile: compiler:Languages\Japanese.isl; InfoBeforeFile: NOTICE.ja.txt
Name: zh; MessagesFile: ChineseSimplified.isl; InfoBeforeFile: NOTICE.zh.txt

[CustomMessages]
en.Failed=%1 · exit code %2
ko.Failed=%1 · 종료 코드 %2
ja.Failed=%1 · 終了コード：%2
zh.Failed=%1 · 退出代码：%2
en.Downloading=Downloading %1 · %2 KiB received
ko.Downloading=%1 내려받는 중 · %2 KiB 받음
ja.Downloading=%1をダウンロード中 · %2KiB受信済み
zh.Downloading=正在下载 %1 · 已接收 %2 KiB
en.Verified=%1 verified · installing
ko.Verified=%1 검증 완료 · 설치 중
ja.Verified=%1の検証が完了しました · インストール中
zh.Verified=%1 已通过验证 · 正在安装
en.AdminFailed=%1 · The administrator step did not finish. Exit code %2
ko.AdminFailed=%1 · 관리자 단계가 완료되지 않았습니다. 종료 코드 %2
ja.AdminFailed=%1 · 管理者権限での処理が完了しませんでした。終了コード：%2
zh.AdminFailed=%1 · 需要管理员权限的操作未完成。退出代码：%2
en.QuitFailed=%1 · Could not quit · %2
ko.QuitFailed=%1 · 종료 실패 · %2
ja.QuitFailed=%1 · 終了できませんでした：%2
zh.QuitFailed=%1 · 退出失败：%2
en.Place=Install location  %1
ko.Place=설치 위치  %1
ja.Place=インストール先：%1
zh.Place=安装位置：%1
en.StopFirst=Quits the app and its server first and stops any running Task. Chats and work records stay.
ko.StopFirst=먼저 앱과 서버를 끝내고 실행 중인 Task를 멈춥니다. 대화와 작업 기록은 남깁니다.
ja.StopFirst=最初にアプリとサーバーを終了し、実行中のTaskを停止します。会話と作業履歴は保持されます。
zh.StopFirst=先退出应用并关闭服务器，停止正在运行的 Task。对话和工作记录将保留。
en.Copies=• Verifies the helper programs that register or remove the sandbox and change folder permissions, then puts them where only administrators can write.
ko.Copies=• 샌드박스 등록·제거와 폴더 권한 변경에 쓸 보조 프로그램을 검증한 뒤 관리자만 쓸 수 있는 위치에 둡니다.
ja.Copies=• サンドボックスの登録と削除、フォルダーの権限変更に使う補助プログラムを検証し、管理者のみが書き込める場所に保存します。
zh.Copies=• 验证用于注册和移除沙盒、更改文件夹权限的辅助程序，然后将其保存到只有管理员才能写入的位置。
en.Node=• Downloads Node.js, which the sandbox needs, from its official site, verifies it and installs it for the whole PC.
ko.Node=• 샌드박스 실행에 필요한 Node.js를 공식 사이트에서 받아 확인하고 PC 전체에 설치합니다.
ja.Node=• サンドボックスの実行に必要なNode.jsを公式サイトからダウンロードし、検証してから、このPCのすべてのユーザー向けにインストールします。
zh.Node=• 从官方网站下载运行沙盒所需的 Node.js，验证后为这台电脑上的所有用户安装。
en.Git=• Downloads and verifies Git from its official site and installs it for the whole PC. If that fails, setup downloads and verifies MinGit for Theora only.
ko.Git=• 공식 사이트에서 Git을 받아 검증하고 PC 전체에 설치합니다. 실패하면 Theora 전용으로 MinGit을 받아 검증하고 설치합니다.
ja.Git=• 公式サイトからGitをダウンロードして検証し、このPCのすべてのユーザー向けにインストールします。失敗した場合はTheora専用のMinGitをダウンロードし、検証してインストールします。
zh.Git=• 从官方网站下载并验证 Git，为这台电脑上的所有用户安装。如果失败，将下载、验证并安装 Theora 专用的 MinGit。
en.MinGit=Theora is using its own copy of MinGit because the shared Git was unavailable. Git features are ready to use.
ko.MinGit=공용 Git을 사용할 수 없어 Theora 전용 MinGit으로 대체했습니다. Git 기능을 사용할 수 있습니다.
ja.MinGit=共用のGitを使用できないため、Theora専用のMinGitに切り替えました。Gitの機能を使用できます。
zh.MinGit=由于共享的 Git 不可用，已改用 Theora 专用的 MinGit。Git 功能现在可用。
en.Register=• Registers the Windows sandbox, which keeps AI commands apart from your account and lets them write only to the folders you allow. Prepares the account theora-sandbox and the group theora-sandbox-users, and stores a random password, encrypted, in HKLM\SOFTWARE\theora-sandbox.
ko.Register=• AI 명령을 사용자와 분리하고 허용한 폴더에만 쓰도록 Windows 샌드박스를 등록합니다. 전용 계정 theora-sandbox와 그룹 theora-sandbox-users를 준비하고 무작위 비밀번호를 암호화해 HKLM\SOFTWARE\theora-sandbox에 저장합니다.
ja.Register=• Windowsサンドボックスを登録し、AIのコマンドをユーザーアカウントから分離して、許可したフォルダーにのみ書き込めるようにします。専用アカウント「theora-sandbox」とグループ「theora-sandbox-users」を用意し、ランダムに生成したパスワードを暗号化してHKLM\SOFTWARE\theora-sandboxに保存します。
zh.Register=• 注册 Windows 沙盒，让 AI 命令与用户账户隔离，只能写入获准的文件夹。设置专用账户 theora-sandbox 和组 theora-sandbox-users，将随机生成的密码加密后保存到 HKLM\SOFTWARE\theora-sandbox。
en.RegisterAgain=• Registers the Windows sandbox again, which keeps AI commands apart from your account and lets them write only to the folders you allow. Prepares the account theora-sandbox and the group theora-sandbox-users, and stores a random password, encrypted, in HKLM\SOFTWARE\theora-sandbox.
ko.RegisterAgain=• AI 명령을 사용자와 분리하고 허용한 폴더에만 쓰도록 Windows 샌드박스를 다시 등록합니다. 전용 계정 theora-sandbox와 그룹 theora-sandbox-users를 준비하고 무작위 비밀번호를 암호화해 HKLM\SOFTWARE\theora-sandbox에 저장합니다.
ja.RegisterAgain=• Windowsサンドボックスを再登録し、AIのコマンドをユーザーアカウントから分離して、許可したフォルダーにのみ書き込めるようにします。専用アカウント「theora-sandbox」とグループ「theora-sandbox-users」を用意し、ランダムに生成したパスワードを暗号化してHKLM\SOFTWARE\theora-sandboxに保存します。
zh.RegisterAgain=• 重新注册 Windows 沙盒，让 AI 命令与用户账户隔离，只能写入获准的文件夹。设置专用账户 theora-sandbox 和组 theora-sandbox-users，将随机生成的密码加密后保存到 HKLM\SOFTWARE\theora-sandbox。
en.Filters=• Applies Windows network filters to that account only. Its internet connections go through Theora, and it can reach local servers on this PC directly. The network of your own account does not change.
ko.Filters=• 이 계정에만 Windows 네트워크 필터를 적용합니다. 인터넷 연결은 Theora를 거치며 이 PC의 로컬 서버에는 직접 연결할 수 있습니다. 사용자 계정의 네트워크는 바꾸지 않습니다.
ja.Filters=• この専用アカウントにのみWindowsのネットワークフィルターを適用します。インターネットにはTheora経由で接続し、このPCのローカルサーバーには直接接続できます。ユーザー自身のアカウントのネットワーク設定は変更しません。
zh.Filters=• 仅对该专用账户应用 Windows 网络筛选器。该账户通过 Theora 连接互联网，可直接连接这台电脑上的本地服务器。用户本人账户的网络设置保持不变。
en.Approval=These steps change settings for the whole PC, so setup asks for administrator approval once. The app itself runs without administrator rights.
ko.Approval=위 작업은 PC 전체 설정을 바꾸므로 관리자 승인을 한 번 요청합니다. 앱은 일반 권한으로 실행합니다.
ja.Approval=これらの操作はPC全体の設定を変更するため、管理者の承認を1回求めます。アプリは標準ユーザーの権限で実行されます。
zh.Approval=以上操作会更改整台电脑的设置，因此安装程序会请求一次管理员批准。应用以普通用户权限运行。
en.ApprovalPath=Check the path of Windows PowerShell in the approval window. It runs only the verified copies, with commands contained in this setup.
ko.ApprovalPath=승인 창에서 Windows PowerShell 경로를 확인하세요. 설치기에 포함한 명령으로 검증된 사본만 실행합니다.
ja.ApprovalPath=承認画面でWindows PowerShellのパスを確認してください。インストーラーに含まれるコマンドで、検証済みのコピーのみを実行します。
zh.ApprovalPath=请在批准窗口中核对 Windows PowerShell 的路径。安装程序使用自带的命令，只运行经过验证的副本。
en.ApprovalRefused=The app is installed even if you refuse. Without the sandbox or a tool, only the features that need it are limited. If the administrator copies are missing, run setup again.
ko.ApprovalRefused=거절해도 앱은 설치됩니다. 샌드박스나 도구가 없으면 관련 기능만 제한됩니다. 관리자 사본이 없으면 설치 프로그램을 다시 실행하세요.
ja.ApprovalRefused=承認しなくてもアプリはインストールされます。サンドボックスやツールがない場合は、それらを必要とする機能のみが制限されます。管理者用のコピーがない場合は、インストーラーを再実行してください。
zh.ApprovalRefused=即使拒绝，应用也会安装。缺少沙盒或工具只会影响依赖它们的功能。如果缺少管理员专用副本，请重新运行安装程序。
en.PrivateNode=The Node.js on this PC is too old, so setup downloads the official archive, verifies it and keeps a copy for Theora only.
ko.PrivateNode=기존 Node.js 버전이 낮아 공식 압축본을 받아 검증하고 Theora 전용 사본을 둡니다.
ja.PrivateNode=インストール済みのNode.jsのバージョンが古いため、公式の圧縮ファイルをダウンロードして検証し、Theora専用のコピーを保存します。
zh.PrivateNode=已安装的 Node.js 版本过低。安装程序将下载并验证官方压缩包，保存一份 Theora 专用的副本。
en.PrivateGit=The Git on this PC is too old, so setup downloads the official archive, verifies it and keeps a copy for Theora only.
ko.PrivateGit=기존 Git 버전이 낮아 공식 압축본을 받아 검증하고 Theora 전용 사본을 둡니다.
ja.PrivateGit=インストール済みのGitのバージョンが古いため、公式の圧縮ファイルをダウンロードして検証し、Theora専用のコピーを保存します。
zh.PrivateGit=已安装的 Git 版本过低。安装程序将下载并验证官方压缩包，保存一份 Theora 专用的副本。
en.Sandbox=Installs the sandbox program in Theora's own folder.
ko.Sandbox=Theora 전용 폴더에 샌드박스 실행 프로그램을 설치합니다.
ja.Sandbox=Theora専用フォルダーにサンドボックスの実行プログラムをインストールします。
zh.Sandbox=将沙盒运行程序安装到 Theora 专用文件夹。
en.Web=Downloads the installer of Microsoft WebView2, which the app window needs, checks Microsoft's signature and installs it. Setup stops if this fails.
ko.Web=앱 창에 필요한 Microsoft WebView2 설치 도우미를 받아 Microsoft 서명을 확인하고 설치합니다. 실패하면 설치를 멈춥니다.
ja.Web=アプリの画面表示に必要なMicrosoft WebView2のインストーラーをダウンロードし、Microsoftの署名を確認してからインストールします。失敗した場合はインストールを中止します。
zh.Web=下载应用窗口所需的 Microsoft WebView2 安装程序，验证 Microsoft 签名后安装。如果失败，将中止安装。
en.ProfileRead=Optional · Lets the sandbox read and run the developer tools and settings in your profile, without administrator approval. It cannot write there, and certificate and password stores are left out. Files such as .npmrc that hold package registry tokens can be read.
ko.ProfileRead=선택 사항 · 관리자 승인 없이 프로필의 개발 도구와 설정을 샌드박스에서 읽고 실행하게 합니다. 쓰기는 허용하지 않고 인증서와 비밀번호 저장소는 제외합니다. 패키지 저장소 토큰이 든 .npmrc 같은 파일은 읽힐 수 있습니다.
ja.ProfileRead=オプション · 管理者の承認なしで、サンドボックスがユーザープロファイル内の開発ツールや設定を読み取り、ツールを実行できるようにします。書き込みは許可せず、証明書とパスワードの保管場所は対象から除きます。パッケージレジストリのトークンを含む.npmrcなどのファイルは読み取られる可能性があります。
zh.ProfileRead=可选 · 无需管理员批准，即可允许沙盒读取用户配置文件夹中的开发工具和设置并运行这些工具。不允许写入，也不开放证书和密码存储区。沙盒可能读取 .npmrc 等含有软件包仓库访问令牌的文件。
en.ProfileShared=The sandboxes of other users can read them too, so turn this off on a shared PC. The first time can take a few minutes. With it off some commands may fail; you can allow it later in the app under Settings → App and status → Check results.
ko.ProfileShared=다른 사용자의 샌드박스에서도 읽을 수 있어 공유 PC에서는 끄는 것을 권합니다. 처음에는 몇 분 걸릴 수 있습니다. 끄면 일부 명령이 실패할 수 있으며 나중에 앱의 설정 → 앱과 상태 → 점검 결과에서 허용할 수 있습니다.
ja.ProfileShared=他のユーザーのサンドボックスからも読み取れるため、共用PCではオフにすることをお勧めします。初回は数分かかることがあります。オフにすると一部のコマンドが失敗する場合があります。後からアプリの「設定」→「アプリと状態」→「動作確認の結果」で許可できます。
zh.ProfileShared=其他用户的沙盒也能读取这些内容，建议在共用电脑上关闭此选项。首次启用可能需要几分钟。关闭后，部分命令可能会失败。以后可在应用的“设置 → 应用与状态 → 检查结果”中允许读取。
en.NoAccount=Could not identify the user account.
ko.NoAccount=사용자 계정을 확인할 수 없습니다.
ja.NoAccount=ユーザーアカウントを確認できませんでした。
zh.NoAccount=无法确认用户账户。
en.BadAccount=The identifier of the user account is wrong.
ko.BadAccount=사용자 계정 식별자가 잘못되었습니다.
ja.BadAccount=ユーザーアカウントの識別子が正しくありません。
zh.BadAccount=用户账户标识符无效。
en.PageTitle=What setup does on this PC
ko.PageTitle=이 PC에서 진행할 작업
ja.PageTitle=このPCで行う操作
zh.PageTitle=将在这台电脑上执行的操作
en.PageText=Check the changes and permissions before you install.
ko.PageText=설치 전에 변경할 항목과 권한을 확인하세요.
ja.PageText=インストールする前に、変更内容と権限を確認してください。
zh.PageText=安装前请确认更改内容和权限。
en.ProfileBox=Allow reading developer tools and settings in my profile (off for a shared PC)
ko.ProfileBox=내 프로필의 개발 도구와 설정 읽기 허용 (공유 PC에서는 끄세요)
ja.ProfileBox=自分のプロファイル内の開発ツールと設定の読み取りを許可する（共用PCではオフにしてください）
zh.ProfileBox=允许读取我的用户配置文件夹中的开发工具和设置（共用电脑请取消勾选）
en.WrongFolder=This setup supports only the current user's Programs\Theora folder.
ko.WrongFolder=이 설치 프로그램은 현재 사용자의 Programs\Theora 폴더만 지원합니다.
ja.WrongFolder=このインストーラーでは、現在のユーザーのPrograms\Theoraフォルダーにのみインストールできます。
zh.WrongFolder=此安装程序仅支持安装到当前用户的 Programs\Theora 文件夹。
en.WebProgress=Downloading the Microsoft WebView2 installer and checking its signature.
ko.WebProgress=Microsoft WebView2 설치 도우미를 받고 서명을 확인하는 중입니다.
ja.WebProgress=Microsoft WebView2のインストーラーをダウンロードし、署名を確認しています。
zh.WebProgress=正在下载 Microsoft WebView2 安装程序并验证签名。
en.NoWeb=Could not confirm that WebView2 is installed. https://go.microsoft.com/fwlink/p/?LinkId=2124703
ko.NoWeb=WebView2 설치를 확인할 수 없습니다. https://go.microsoft.com/fwlink/p/?LinkId=2124703
ja.NoWeb=WebView2がインストールされていることを確認できませんでした。https://go.microsoft.com/fwlink/p/?LinkId=2124703
zh.NoWeb=无法确认是否已安装 WebView2。https://go.microsoft.com/fwlink/p/?LinkId=2124703
en.Preparing=Preparing the programs it needs and the sandbox.
ko.Preparing=필요한 프로그램과 샌드박스를 준비하는 중입니다.
ja.Preparing=必要なプログラムとサンドボックスを準備しています。
zh.Preparing=正在准备所需的程序和沙盒。
en.PreparingLong=Installing the tools and allowing profile reads can take a few minutes.
ko.PreparingLong=도구 설치와 프로필 읽기 허용에는 몇 분 걸릴 수 있습니다.
ja.PreparingLong=ツールのインストールとプロファイルの読み取り許可の設定には、数分かかることがあります。
zh.PreparingLong=安装工具并授予用户配置文件夹的读取权限可能需要几分钟。
en.InstalledWithProblems=The app is installed. Fix the problems below, then run setup again.
ko.InstalledWithProblems=앱은 설치했습니다. 아래 문제가 해결되면 설치 프로그램을 다시 실행하세요.
ja.InstalledWithProblems=アプリはインストールされました。以下の問題を解決してから、インストーラーを再実行してください。
zh.InstalledWithProblems=应用已安装。请解决以下问题，然后重新运行安装程序。
en.DeleteGrants=All profile reads and lasting write permissions given by this account are taken back. This also applies to this Windows account's other Theora homes.
ko.DeleteGrants=이 계정의 프로필 읽기와 유지 중인 쓰기 허용은 모두 거둡니다. 같은 Windows 계정의 다른 Theora 홈에도 적용됩니다.
ja.DeleteGrants=このアカウントで許可したプロファイルの読み取り権限と、現在も有効な永続的な書き込み権限をすべて取り消します。同じWindowsアカウントの他のTheoraホームにも適用されます。
zh.DeleteGrants=将撤销此账户授予的所有用户配置文件夹读取权限和仍然有效的持久写入权限。此操作也适用于同一 Windows 账户下的其他 Theora 主目录。
en.DeleteData=Also permanently delete the whole installation folder, and the logins and WebView2 data that every Theora home shares?
ko.DeleteData=설치 폴더 전체와 모든 Theora 홈이 공유하는 로그인 정보 및 WebView2 자료도 영구 삭제할까요?
ja.DeleteData=インストールフォルダー全体と、すべてのTheoraホームで共有しているログイン情報およびWebView2のデータも完全に削除しますか？
zh.DeleteData=要同时永久删除整个安装文件夹以及所有 Theora 主目录共用的登录信息和 WebView2 数据吗？
en.DeleteKeeps=Choose No to keep your chats and work data. The shared Node.js, Git and WebView2 stay.
ko.DeleteKeeps=아니요를 선택하면 대화와 작업 자료가 남습니다. 공용 Node.js, Git, WebView2는 유지합니다.
ja.DeleteKeeps=「いいえ」を選ぶと、会話と作業データが残ります。共用のNode.js、Git、WebView2は削除されません。
zh.DeleteKeeps=选择“否”将保留对话和工作数据。共用的 Node.js、Git 和 WebView2 将保留。
en.Unregister=Deletes the sandbox account and group registered on this PC, the record of its encrypted password and its network filters. These are settings for the whole PC, so this needs administrator approval, and other users can no longer use this sandbox either.
ko.Unregister=이 PC에 등록한 샌드박스 계정과 그룹, 암호화한 비밀번호 기록과 네트워크 필터를 지웁니다. PC 전체 설정이므로 관리자 승인이 필요하며 다른 사용자도 이 샌드박스를 쓸 수 없게 됩니다.
ja.Unregister=このPCに登録したサンドボックスのアカウントとグループ、暗号化されたパスワードの記録、ネットワークフィルターを削除します。PC全体の設定を変更するため、管理者の承認が必要です。他のユーザーもこのサンドボックスを使えなくなります。
zh.Unregister=将删除这台电脑上注册的沙盒账户和组、加密的密码记录以及网络筛选器。此操作会更改整台电脑的设置，需要管理员批准。其他用户也将无法再使用此沙盒。
en.UnregisterGrants=After that, the current user's profile reads and lasting write permissions are all taken back. This can take a few minutes.
ko.UnregisterGrants=등록을 지운 뒤 현재 사용자의 프로필 읽기와 유지 중인 쓰기 권한도 모두 거둡니다. 몇 분 걸릴 수 있습니다.
ja.UnregisterGrants=登録の削除後、現在のユーザーが許可したプロファイルの読み取り権限と永続的な書き込み権限もすべて取り消します。数分かかることがあります。
zh.UnregisterGrants=取消注册后，还将撤销当前用户授予的所有用户配置文件夹读取权限和持久写入权限。此操作可能需要几分钟。
en.UnregisterPath=An unsigned build shows an unknown publisher. Check this program path in the approval window.
ko.UnregisterPath=서명하지 않은 버전은 알 수 없는 게시자로 표시됩니다. 승인 창에서 다음 실행 경로를 확인하세요.
ja.UnregisterPath=署名のないバージョンでは、発行元が不明と表示されます。承認画面で次の実行ファイルのパスを確認してください。
zh.UnregisterPath=未签名的版本会显示“未知发布者”。请在批准窗口中核对以下程序路径。
en.UnregisterAsk=Also delete the registration for the whole PC? Choose No to keep it and remove only the app.
ko.UnregisterAsk=PC 전체 등록도 지울까요? 아니요를 고르면 등록을 남기고 앱만 제거합니다.
ja.UnregisterAsk=このPC全体のサンドボックス登録も削除しますか？「いいえ」を選ぶと、登録を残してアプリのみをアンインストールします。
zh.UnregisterAsk=要同时取消这台电脑上对所有用户生效的沙盒注册吗？选择“否”将保留注册，仅卸载应用。
en.Removing=Removing the registration, permissions and program files.
ko.Removing=등록과 사용 권한, 프로그램 파일을 정리하고 있습니다.
ja.Removing=登録とアクセス許可の処理、およびプログラムファイルの削除を行っています。
zh.Removing=正在处理注册信息、撤销权限并删除程序文件。
en.Kept=The sandbox registration for the whole PC was kept. %1
ko.Kept=PC 전체 샌드박스 등록을 남겼습니다. %1
ja.Kept=このPC全体のサンドボックス登録は保持されました。%1
zh.Kept=已保留这台电脑上对所有用户生效的沙盒注册。%1
en.KeptNext=Make sure no other user needs it, then run theora-srt windows-uninstall with Theora's sandbox tool of the registered version. This needs administrator approval.
ko.KeptNext=다른 사용자가 쓰지 않는지 확인한 뒤 등록 버전에 맞는 Theora용 샌드박스 도구로 theora-srt windows-uninstall을 실행하세요. 관리자 승인이 필요합니다.
ja.KeptNext=他のユーザーが使用していないことを確認してから、登録済みのバージョンに対応するTheora用サンドボックスツールで「theora-srt windows-uninstall」を実行してください。管理者の承認が必要です。
zh.KeptNext=请确认没有其他用户在使用此沙盒，然后使用与注册版本匹配的 Theora 沙盒工具运行 theora-srt windows-uninstall。此操作需要管理员批准。
en.RemoveProblems=Some items could not be removed. Fix the cause, then run the uninstaller again.
ko.RemoveProblems=일부 항목을 지우지 못했습니다. 원인을 해결한 뒤 제거를 다시 실행하세요.
ja.RemoveProblems=一部の項目を削除できませんでした。原因を解決してから、アンインストーラーを再実行してください。
zh.RemoveProblems=部分项目删除失败。请解决问题后重新运行卸载程序。
en.NotUpdated=The update did not go through.
ko.NotUpdated=업데이트하지 못했습니다.
ja.NotUpdated=アップデートできませんでした。
zh.NotUpdated=更新失败。
en.NeedsApproval=This version needs administrator approval, which only someone at the PC can give. Update from the Theora app on the PC.
ko.NeedsApproval=이 버전을 설치하려면 PC에서만 할 수 있는 관리자 승인이 필요합니다. PC의 Theora 앱에서 업데이트하세요.
ja.NeedsApproval=このバージョンのインストールには、PC上でのみ行える管理者の承認が必要です。PCのTheoraアプリからアップデートしてください。
zh.NeedsApproval=安装此版本需要管理员批准，且只能在电脑上批准。请在电脑上的 Theora 应用中更新。

[Files]
Source: "{#Payload}\theora-setup.exe"; DestDir: "{app}\setup"; Flags: ignoreversion
Source: "{#Payload}\srt-win.exe"; DestDir: "{app}\setup"; Flags: ignoreversion
Source: "{#Payload}\offline.tgz"; Flags: dontcopy nocompression
Source: "{#Payload}\theora-app.exe"; DestDir: "{app}\bin"; Flags: ignoreversion
Source: "{#Payload}\theora-worker.exe"; DestDir: "{app}\bin"; Flags: ignoreversion
Source: "{#Payload}\theora-asr.exe"; DestDir: "{app}\bin"; Flags: ignoreversion
Source: "NOTICE.en.txt"; DestDir: "{app}\licenses"; DestName: "NOTICE.txt"; Languages: en; Flags: ignoreversion
Source: "NOTICE.txt"; DestDir: "{app}\licenses"; Languages: ko; Flags: ignoreversion
Source: "NOTICE.ja.txt"; DestDir: "{app}\licenses"; DestName: "NOTICE.txt"; Languages: ja; Flags: ignoreversion
Source: "NOTICE.zh.txt"; DestDir: "{app}\licenses"; DestName: "NOTICE.txt"; Languages: zh; Flags: ignoreversion
Source: "{#Payload}\stage\licenses\*"; DestDir: "{app}\licenses"; Flags: recursesubdirs ignoreversion

[Icons]
Name: "{userprograms}\Theora"; Filename: "{app}\bin\theora-app.exe"; WorkingDir: "{app}\bin"

[Registry]
; registry.ps1 takes these away and tells what it could not. uninsdeletekey would keep that to itself.
Root: HKCU; Subkey: "Software\Classes\theora"; ValueType: string; ValueData: "URL:Theora"
Root: HKCU; Subkey: "Software\Classes\theora"; ValueType: string; ValueName: "URL Protocol"; ValueData: ""
Root: HKCU; Subkey: "Software\Classes\theora\shell\open\command"; ValueType: string; ValueData: """{app}\bin\theora-app.exe"" ""%1"""

[Code]
const
  NL = #13#10;
  WebKey = 'Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}';
var
  Helper, Plan, AdminArgs, Sid, ProtectedDir, LastStep, Problems, Refusal, Notice: String;
  Profile: TNewCheckBox;
  NeedWeb, NeedCopies, Installed: Boolean;
  Unseen: Cardinal;

function Has(Item: String): Boolean;
begin
  Result := Pos(' ' + Item + ' ', ' ' + Plan + ' ') > 0;
end;

// Go writes UTF-8. Inno decodes both Exec output streams (including --quit)
// as UTF-8. Only raw file bytes need explicit decoding.
function Invoke(Args: String): String;
var
  Code, I: Integer;
  Output: TExecOutput;
  Reason: String;
begin
  Result := '';
  if not ExecAndCaptureOutput(Helper, Args + ' ' + ActiveLanguage, ExtractFileDir(Helper), SW_HIDE,
      ewWaitUntilTerminated, Code, Output) then
    RaiseException(Helper + ' · ' + SysErrorMessage(Code));
  if (Copy(Args, 1, 5) = 'apply') and (GetArrayLength(Output.StdOut) > 0) then begin
    Notice := CustomMessage('MinGit');
    for I := 0 to GetArrayLength(Output.StdOut) - 1 do
      Notice := Notice + NL + Output.StdOut[I];
    Log(Notice);
  end;
  if (Code <> 0) or Output.Error then begin
    Reason := FmtMessage(CustomMessage('Failed'), [Helper + ' ' + Args, IntToStr(Code)]);
    for I := 0 to GetArrayLength(Output.StdErr) - 1 do
      Reason := Reason + NL + Output.StdErr[I];
    Log(Reason);
    RaiseException(Reason);
  end;
  if GetArrayLength(Output.StdOut) > 0 then Result := Output.StdOut[0];
end;

function PowerShell: String;
begin
  Result := ExpandConstant('{sys}\WindowsPowerShell\v1.0\powershell.exe');
end;

procedure Problem(S: String);
begin
  Log(S);
  Problems := Problems + NL + S;
end;

function SetTimer(Wnd, Id: Cardinal; Interval: Cardinal; Callback: Cardinal): Cardinal;
  external 'SetTimer@user32.dll stdcall';
function KillTimer(Wnd, Id: Cardinal): Boolean;
  external 'KillTimer@user32.dll stdcall';

function Updating: Boolean;
begin
  Result := ExpandConstant('{param:UPDATE|0}') = '1';
end;

// Nobody may be at the PC when the update was asked for from elsewhere. Waiting for an approval would then keep the app
// away, so this finds out before it ends the app or changes anything.
procedure RequireNoApproval;
begin
  if (ExpandConstant('{param:APPROVE|1}') = '0') and (NeedCopies or (AdminArgs <> '')) then
    RaiseException(CustomMessage('NeedsApproval'));
end;

// An update runs without a window. This one appears when there is something to wait for or to approve.
procedure ShowWizard;
begin
  if Unseen <> 0 then KillTimer(0, Unseen);
  Unseen := 0;
  WizardForm.Show;
  WizardForm.BringToFront;
end;

procedure ShowSlow(Wnd: Cardinal; Msg: Cardinal; Id: Cardinal; Tick: Cardinal);
begin
  ShowWizard;
end;

procedure DownloadProgress(Wnd: Cardinal; Msg: Cardinal; Id: Cardinal; Tick: Cardinal);
var
  Data: AnsiString;
  Name, Line: String;
  I, Count: Integer;
begin
  if not LoadStringFromFile(ProtectedDir + '\download.txt', Data) then exit;
  Line := UTF8Decode(Data);
  I := Pos(' ', Line);
  if I = 0 then exit;
  Name := Copy(Line, 1, I-1);
  Count := StrToIntDef(Copy(Line, I+1, Length(Line)), -2);
  if Count >= 0 then
    Line := FmtMessage(CustomMessage('Downloading'), [Name, IntToStr(Count div 1024)])
  else if Count = -1 then Line := FmtMessage(CustomMessage('Verified'), [Name])
  else exit;
  WizardForm.StatusLabel.Caption := Line;
  WizardForm.StatusLabel.Update;
end;

function Elevated: Boolean;
var
  Code: Integer;
  Source, Actions, Params: String;
  Timer: Cardinal;
begin
  Source := ExpandConstant('{tmp}');
  StringChangeEx(Source, '''', '''''', True);
  if AdminArgs <> '' then Actions := AdminArgs + ' ' + ActiveLanguage;
  Params := '-NoProfile -NonInteractive -Command "& ([scriptblock]::Create([Text.Encoding]::UTF8.GetString([Convert]::FromBase64String(''{#Bootstrap}'')))) ''' +
    Source + ''' ''' + Sid + ''' ''' + Actions + '''"';
  if Updating then ShowWizard;
  Timer := 0;
  if Has('node') or Has('git') then
    Timer := SetTimer(0, 0, 250, CreateCallback(@DownloadProgress));
  try
    Result := ShellExec('runas', PowerShell, Params, ExpandConstant('{win}'), SW_HIDE, ewWaitUntilTerminated, Code);
  finally
    if Timer <> 0 then KillTimer(0, Timer);
  end;
  if not Result then
    Problem(PowerShell + ' · ' + SysErrorMessage(Code))
  else if Code <> 0 then
    Problem(FmtMessage(CustomMessage('AdminFailed'), [ProtectedDir, IntToStr(Code)]));
end;

procedure Progress(const S: String; const Error, FirstLine: Boolean);
begin
  Log(S);
  LastStep := S;
  if IsUninstaller then begin
    UninstallProgressForm.StatusLabel.Caption := S;
    UninstallProgressForm.StatusLabel.Update;
  end else begin
    WizardForm.PreparingLabel.Caption := S;
    WizardForm.PreparingLabel.Visible := True;
    WizardForm.PreparingLabel.Update;
  end;
end;

procedure StopApp;
var
  App: String;
  Code: Integer;
begin
  // The installed --quit may still trust a stale process ID.
  if FileExists(ExpandConstant('{app}\data\desktop.quit')) then Invoke('prepare-quit');
  App := ExpandConstant('{app}\bin\theora-app.exe');
  if not FileExists(App) then exit;
  LastStep := '';
  if not ExecAndLogOutput(App, '--quit', ExtractFileDir(App), SW_HIDE, ewWaitUntilTerminated, Code, @Progress) then
    RaiseException(App + ' · ' + SysErrorMessage(Code));
  if Code <> 0 then RaiseException(FmtMessage(CustomMessage('QuitFailed'), [App, LastStep]));
end;

// An update has nobody to ask about a program that is in use. It finds out before it replaces the first one, so that no
// two releases mix.
procedure RequireFree(Path: String);
var
  I: Integer;
begin
  if not FileExists(Path) then exit;
  for I := 1 to 20 do
    try
      TFileStream.Create(Path, fmOpenReadWrite or fmShareExclusive).Free;
      exit;
    except
      if I = 20 then RaiseException(GetExceptionMessage);
      Sleep(250);
    end;
end;

function WebInstalled(Root: Integer): Boolean;
var
  V: String;
begin
  Result := RegQueryStringValue(Root, WebKey, 'pv', V) and (V <> '') and (V <> '0.0.0.0');
end;

function Explanation: String;
begin
  Result := FmtMessage(CustomMessage('Place'), [ExpandConstant('{localappdata}\Programs\Theora')]) + NL;
  if FileExists(ExpandConstant('{localappdata}\Programs\Theora\bin\theora-app.exe')) then
    Result := Result + CustomMessage('StopFirst') + NL;
  NeedCopies := Has('admin');
  if NeedCopies then begin
    Result := Result + NL + CustomMessage('Copies') + NL + ProtectedDir;
  end;
  if Has('node') then begin
    AdminArgs := AdminArgs + ' node';
    Result := Result + NL + CustomMessage('Node');
  end;
  if Has('git') then begin
    AdminArgs := AdminArgs + ' git';
    Result := Result + NL + CustomMessage('Git');
  end;
  if Has('register') then begin
    AdminArgs := AdminArgs + ' register';
    Result := Result + NL;
    if Has('existing') then Result := Result + CustomMessage('RegisterAgain')
    else Result := Result + CustomMessage('Register');
    Result := Result + NL + CustomMessage('Filters');
  end;
  if NeedCopies or (AdminArgs <> '') then
    Result := Result + NL + NL + CustomMessage('Approval') + NL +
      CustomMessage('ApprovalPath') + NL + PowerShell + NL +
      CustomMessage('ApprovalRefused') + NL;
  if Has('private-node') then Result := Result + NL + CustomMessage('PrivateNode');
  if Has('private-git') then Result := Result + NL + CustomMessage('PrivateGit');
  if Has('npm') then Result := Result + NL + CustomMessage('Sandbox');
  if NeedWeb then Result := Result + NL + CustomMessage('Web');
  if Has('profile') then
    Result := Result + NL + NL + CustomMessage('ProfileRead') +
      NL + CustomMessage('ProfileShared');
end;

procedure InitializeWizard;
var
  Page: TOutputMsgMemoWizardPage;
  I: Integer;
begin
  ExtractTemporaryFile('theora-setup.exe');
  ExtractTemporaryFile('srt-win.exe');
  Helper := ExpandConstant('{tmp}\theora-setup.exe');
  Sid := Invoke('identity');
  if Pos('S-1-', Sid) <> 1 then RaiseException(CustomMessage('NoAccount'));
  for I := 5 to Length(Sid) do
    if Pos(Sid[I], '0123456789-') = 0 then RaiseException(CustomMessage('BadAccount'));
  ProtectedDir := ExpandConstant('{commonpf64}\Theora-') + Sid;
  Plan := Invoke('plan');
  NeedWeb := not (WebInstalled(HKLM32) or WebInstalled(HKCU));
  Page := CreateOutputMsgMemoPage(wpInfoBefore, CustomMessage('PageTitle'),
    CustomMessage('PageText'), '', '');
  // The constructor takes ANSI/RTF bytes. Text accepts Unicode directly.
  Page.RichEditViewer.Text := Explanation;
  Log(Page.RichEditViewer.Text);
  Profile := TNewCheckBox.Create(Page);
  Profile.Parent := Page.Surface;
  Profile.Visible := Has('profile');
  Profile.Checked := Has('profile') and (ExpandConstant('{param:PROFILE|1}') <> '0');
  Profile.Caption := CustomMessage('ProfileBox');
  Profile.SetBounds(0, Page.SurfaceHeight - ScaleY(24), Page.SurfaceWidth, ScaleY(24));
  Page.RichEditViewer.Height := Profile.Top - ScaleY(8);
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
begin
  Result := '';
  try
    if CompareText(ExpandConstant('{app}'), ExpandConstant('{localappdata}\Programs\Theora')) <> 0 then
      RaiseException(CustomMessage('WrongFolder'));
    RequireNoApproval;
    if NeedWeb then begin
      Progress(CustomMessage('WebProgress'), False, True);
      Invoke('webview');
      if not (WebInstalled(HKLM32) or WebInstalled(HKCU)) then
        RaiseException(CustomMessage('NoWeb'));
    end;
    StopApp;
    if Updating then begin
      Unseen := SetTimer(0, 0, 15000, CreateCallback(@ShowSlow));
      RequireFree(ExpandConstant('{app}\bin\theora-app.exe'));
      RequireFree(ExpandConstant('{app}\bin\theora-worker.exe'));
      RequireFree(ExpandConstant('{app}\bin\theora-asr.exe'));
    end;
    if Has('npm') and not FileExists(ExpandConstant('{tmp}\offline.tgz')) then ExtractTemporaryFile('offline.tgz');
  except
    Result := GetExceptionMessage;
  end;
  Refusal := Result;
end;

procedure CurStepChanged(Step: TSetupStep);
var
  Args: String;
begin
  if Step <> ssPostInstall then exit;
  Installed := True;
  Args := 'apply';
  WizardForm.StatusLabel.Caption := CustomMessage('Preparing');
  if NeedCopies or (AdminArgs <> '') then begin
    try
      if Elevated then Args := Args + ' attempted';
    except
      Problem(GetExceptionMessage);
    end;
  end;
  WizardForm.StatusLabel.Caption := CustomMessage('Preparing');
  if Profile.Checked then begin
    Args := Args + ' grant';
    WizardForm.StatusLabel.Caption := CustomMessage('PreparingLong');
  end;
  try
    Invoke(Args);
  except
    Problem(GetExceptionMessage);
  end;
  if Notice <> '' then SuppressibleMsgBox(Notice, mbInformation, MB_OK, IDOK);
  if Problems <> '' then SuppressibleMsgBox(CustomMessage('InstalledWithProblems') + NL + Problems, mbError, MB_OK, IDOK);
end;

// The app that asked for this setup has quit, or waits to hear why it did not have to. Open it whatever became of the
// setup. It reads what went wrong from beside the setup, and removes both.
procedure DeinitializeSetup;
var
  App, Why: String;
  Code: Integer;
begin
  if not Updating then exit;
  if Unseen <> 0 then KillTimer(0, Unseen);
  if not Installed then Why := CustomMessage('NotUpdated') + NL + Refusal
  else if Problems <> '' then Why := CustomMessage('InstalledWithProblems') + NL + Problems;
  if Why <> '' then begin
    Log(Why);
    SaveStringToFile(ExpandConstant('{src}\failure.txt'), UTF8Encode(Why), False);
  end;
  if Notice <> '' then
    if not SaveStringToFile(ExpandConstant('{src}\notice.txt'), UTF8Encode(Notice), False) then
      Log(ExpandConstant('{src}\notice.txt') + ' · ' + SysErrorMessage(DLLGetLastError));
  App := ExpandConstant('{localappdata}\Programs\Theora\bin\theora-app.exe');
  if not Exec(App, '', ExtractFileDir(App), SW_SHOWNORMAL, ewNoWait, Code) then
    Log(App + ' · ' + SysErrorMessage(Code));
end;

procedure CurUninstallStepChanged(Step: TUninstallStep);
var
  Args, Details, Kept: String;
  DeleteData: Boolean;
begin
  if Step <> usUninstall then exit;
  Helper := ExpandConstant('{app}\setup\theora-setup.exe');
  StopApp;
  Args := 'remove';
  DeleteData := ExpandConstant('{param:DELETEDATA|0}') = '1';
  if not UninstallSilent then
    DeleteData := MsgBox(CustomMessage('DeleteGrants') + NL + NL + CustomMessage('DeleteData') + NL +
      ExpandConstant('{app}') + NL + ExpandConstant('{%USERPROFILE}\.theora\secrets') + NL +
      CustomMessage('DeleteKeeps'), mbConfirmation, MB_YESNO or MB_DEFBUTTON2) = IDYES;
  if DeleteData then Args := Args + ' data';
  try
    if not UninstallSilent then begin
      Plan := Invoke('remove-plan');
      if Has('remove') then begin
        Sid := Invoke('identity');
        Details := CustomMessage('Unregister') + NL +
          CustomMessage('UnregisterGrants') + NL +
          CustomMessage('UnregisterPath') + NL +
          ExpandConstant('{commonpf64}\Theora-') + Sid + '\srt-win.exe';
        if MsgBox(Details + NL + NL + CustomMessage('UnregisterAsk'), mbConfirmation, MB_YESNO) = IDYES then
          Args := Args + ' registration';
      end;
    end;
  except
    Log(GetExceptionMessage);
  end;
  UninstallProgressForm.StatusLabel.Caption := CustomMessage('Removing');
  try
    Kept := Invoke(Args);
    if Kept <> '' then begin
      Details := FmtMessage(CustomMessage('Kept'), [Kept]) + NL +
        CustomMessage('KeptNext');
      Log(Details);
      SuppressibleMsgBox(Details, mbInformation, MB_OK, IDOK);
    end;
  except
    Problem(GetExceptionMessage);
  end;
  if Problems <> '' then begin
    SuppressibleMsgBox(CustomMessage('RemoveProblems') + NL + Problems, mbError, MB_OK, IDOK);
    Abort;
  end;
end;
