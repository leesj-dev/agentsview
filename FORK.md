# 이 fork의 작업 방식

이 저장소는 upstream(`kenn-io/agentsview`)을 fork해서 개인 실사용과 UI 개편을
함께 진행한다. upstream에 보내는 PR과 fork 전용 변경을 섞지 않는 것이 핵심이다.

## 저장소와 브랜치

| 이름 | 위치 | 용도 |
| --- | --- | --- |
| `upstream` | `kenn-io/agentsview` | 원본. 직접 push하지 않는다. |
| `origin` | 개인 fork | `main`과 PR 브랜치를 올리는 곳 |
| `main` | fork | 실사용 + UI 개편. upstream/main을 주기적으로 병합한다. |
| `feat/chatgpt-intelligent-ui-markup` | fork → upstream PR #3704 | upstream/main 기준. fork 전용 변경 금지 |
| `fix/chatgpt-export-images` | fork → upstream PR #3702 | upstream/main 기준. fork 전용 변경 금지 |

PR 브랜치는 항상 `upstream/main`에서 시작한다. PR을 고치면 PR 브랜치에 먼저
커밋하고, 같은 변경을 `main`에도 병합하거나 cherry-pick한다. 반대 방향(main →
PR 브랜치)은 하지 않는다.

## 폴더(worktree) 배치

한 폴더에서 브랜치를 바꿔 가며 쓰지 않고, 브랜치마다 폴더를 따로 둔다.

| 폴더 | 브랜치 |
| --- | --- |
| 저장소 루트 | `main` |
| `.claude/worktrees/pr-3704-chatgpt-markup` | PR #3704 |
| `.claude/worktrees/pr-3702-chatgpt-images` | PR #3702 |

새 PR을 시작할 때:

```bash
git fetch upstream
git worktree add -b fix/<이름> .claude/worktrees/<이름> upstream/main
```

한 브랜치는 한 번에 한 에이전트(Claude, Codex, Antigravity 중 하나)만 수정한다.

## upstream 따라가기

```bash
git fetch upstream
git switch main && git merge upstream/main
```

충돌이 자주 나는 곳은 UI 개편과 겹치는 `frontend/src/app.css`와 Bits UI로 바꾼
컴포넌트다. fork의 디자인 토큰은 layer 밖에 두므로 kit-ui의 layer 토큰보다 항상
우선한다.

## 실사용 데이터와 개발 데이터

- 실사용 아카이브는 항상 켜 두는 Mac(이하 서버)의 `~/.agentsview/sessions.db`다.
  MCP 클라이언트가 24시간 붙을 수 있도록 개발용 노트북이 아니라 서버에 둔다.
  upstream 원본 로그가 사라지면 되살릴 수 없으므로 지우거나 다시 만들지 않는다.
- 서버는 자기 세션을 직접 읽고, 노트북 세션은 SSH 원격 동기화로 가져온다(아래
  "원격 기기 연결"). 노트북이 잠든 동안 생긴 세션은 노트북이 깨어난 뒤 다음
  동기화에서 들어온다.
- 서버의 daemon은 fork `main` 빌드 하나만 `~/.local/bin/agentsview`에서 launchd
  에이전트(`io.agentsview.daemon`)로 돈다. 로그인할 때 켜지고, 죽으면 다시 뜬다.
  Homebrew cask나 데스크톱 앱(upstream 릴리스)은 설치하지 않는다. upstream 빌드가
  같은 데이터 폴더에 붙으면 fork가 올린 data version을 읽게 되고, 그때의 동작은
  보장되지 않는다.
- 노트북에서 고친 코드는 `make deploy-remote`로 서버에 올린다. 노트북에서
  빌드하고, 바이너리를 SSH로 복사하고, launchd 에이전트를 다시 띄운 뒤 새 커밋이
  응답할 때까지 기다린다. 두 기기 모두 Apple Silicon이라 서버에 Go가 필요 없다.
  대상 호스트는 git에 올리지 않는 `local.mk`에 적는다.

```bash
echo 'DEPLOY_HOST = <서버의 ssh 별칭>' > local.mk   # 처음 한 번
make deploy-remote
```

- 서버 daemon은 127.0.0.1에서만 받고, `tailscale serve --bg --https=8443 8080`이
  tailnet 안에서만 HTTPS로 열어 준다. 443은 아래 MCP 게이트웨이가 쓰므로 웹 UI와
  daemon API는 `https://<서버의 tailnet 이름>:8443`이다. 서버 `config.toml` 맨 위의
  `public_url`도 이 주소(포트 포함)로 맞춘다. 서명되지 않은 바이너리는 macOS
  방화벽이 외부 수신을 막고, 배포할 때마다 바이너리가 바뀌어 예외 등록도 유지되지
  않기 때문에 tailscale을 거친다. `require_auth`를 켜 두므로 API와 MCP는 서버
  `config.toml`의 `auth_token`이 필요하다.
- 노트북의 MCP 클라이언트는 서버를 가리킨다. 토큰은 권한 600 파일에 둔다.

```bash
claude mcp add --scope user agentsview -- agentsview mcp \
  --server https://<서버의 tailnet 이름>:8443 --server-token-file ~/.agentsview/server-token
```

- ChatGPT·claude.ai 같은 웹 커넥터는 OpenAI·Anthropic 서버에서 접속하므로
  tailnet 안에 있지 않다. 그래서 서버에서 MCP OAuth 게이트웨이를 따로 띄우고
  Tailscale Funnel로 443만 인터넷에 연다. 웹 UI(8443)는 계속 tailnet 전용이다.
  ChatGPT는 8443 같은 비표준 포트로는 요청을 보내지 않으므로(게이트웨이 로그에
  아무것도 남지 않고 "Couldn't discover OAuth settings"가 뜬다) 반드시 443을 쓴다.
  - launchd 에이전트 `io.agentsview.mcp-http`가
    `agentsview mcp --http 127.0.0.1:8085`를 상시 실행한다. 요청마다 method,
    경로, 상태 코드, User-Agent가 `~/.agentsview/mcp-http.log`에 남는다.
  - `tailscale funnel --bg --https=443 8085`로 공개한다. 끌 때는
    `tailscale funnel --https=443 off`. tailnet 정책에서 Funnel을 한 번 허용해야
    한다.
  - 서버 `config.toml`의 `[mcp_oauth]`에 `public_url`(포트 없는
    `https://<서버의 tailnet 이름>`), `google_client_id`,
    `google_client_secret_file`(권한 600), `allowed_emails`를 둔다. Google Cloud
    OAuth 클라이언트(Web application)의 redirect URI는
    `https://<서버의 tailnet 이름>/oauth/callback` 하나면 되고, JavaScript origin은
    필요 없다.
  - `require_auth`가 켜져 있으므로 공개 포트도 OAuth 토큰이나 `auth_token` 없이는
    `/mcp`에 `401`을 돌려준다. 로그인은 `allowed_emails`의 Google 계정만 통과한다.
  - ChatGPT는 Plugins의 "Add custom MCP server"에서 Connection을 Server URL로 두고
    `https://<서버의 tailnet 이름>/mcp`, 인증은 OAuth로 추가한다. Tunnel 옵션은
    OpenAI Platform tunnel과 `tunnel-client`가 필요하고, 인가 서버는 터널을 타지
    않아 결국 공개 주소가 필요하므로 쓰지 않는다.
  - `make deploy-remote`는 이 에이전트가 등록되어 있으면 함께 다시 띄운다.
- 브랜치 빌드(특히 PR 브랜치와 migration이 있는 변경)는 실사용 DB에 바로 붙이지
  않고 스냅샷에서 먼저 돌린다.

```bash
# 실사용 DB를 tmp/prod-snapshot으로 복사(WAL 안전)하고 그 복사본으로 서버를 띄운다.
# config.toml은 복사하지 않으므로 원격 sync는 꺼진다.
make dev-snapshot
# 이미 만든 스냅샷을 다시 쓰려면
RESNAPSHOT=0 make dev-snapshot
```

UI를 고칠 때는 backend와 frontend를 따로 띄운다. `make dev`는
`AGENTSVIEW_DATA_DIR`가 없으면 실사용 데이터 폴더를 쓰므로 반드시 지정한다.

```bash
AGENTSVIEW_DATA_DIR="$PWD/tmp/prod-snapshot" make dev   # Go 서버, 저장 시 재빌드
make frontend-dev                                       # Vite 개발 서버
```

## 원격 기기 연결

서버 `config.toml`의 `[[remote_hosts]]`가 노트북 세션을 서버 아카이브로 가져온다.
SSH 방식만 쓴다. HTTP 방식은 참고용으로만 적어 둔다. 서버는 받은 원본 파일의
사본을 `~/.agentsview/remote-mirrors`에 계속 보관하므로, 노트북의 세션 폴더 크기만큼
서버 디스크가 필요하다.

- `transport = "ssh"`: 상대 기기에 agentsview 설치나 daemon이 필요 없다. 이 기기가
  `ssh`로 접속해서 필요한 바이너리를 올리고 세션을 읽어 온다. `destination`은
  `~/.ssh/config`의 별칭이고, 비밀번호 없이 접속되어야 한다
  (`ssh -o BatchMode=yes <별칭> true`로 확인).
- `transport = "http"`: 상대 기기에서 agentsview daemon이 돌고 있어야 한다. 그
  daemon의 URL과 토큰으로 가져온다.

수동으로 한 번 가져오려면 `agentsview source sync --host <host>`를 실행한다.

## 검사

```bash
go test -tags fts5 ./internal/<pkg> -run <Name>
go vet -tags fts5 ./...
npm --prefix frontend run check
npm --prefix frontend run test
```

macOS에서 Codex·Freebuff 경로 테스트가 `/var`와 `/private/var` 차이로 실패하면
`TMPDIR=/private/tmp`를 지정해 다시 실행한다.
