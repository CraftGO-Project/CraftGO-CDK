<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/CDK-logo-full-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="assets/CDK-logo-full.svg">
    <img alt="CraftGO Development Kit 5" src="assets/CDK-logo-full.png" width="344">
  </picture>
</p>

# CraftGO-CDK

**CDK (CraftGO Core Development Kit)**: CoreModule(Go, CoreServer 옆에서 도는 모듈)이 임포트하는 Go 패키지입니다 (CraftGO-Docs D82).
마크 서버 쪽 Kotlin 모듈은 Framework, 웹패널 스크립트(Python·JS)는 RESR SDK(CraftGO-RESR-ScriptSDK)라 부르고, CDK와 섞지 않습니다.

| 패키지 | 무엇 |
|---|---|
| `github.com/CraftGO-Project/CraftGO-CDK/v5/coremodule` | `Connect` → 핸들러 → `Run`. 플레이어·패킷·Redis·RESR·명령·모듈 간 호출·웹패널 탭·짝 jar·`DataDir` |
| `github.com/CraftGO-Project/CraftGO-CDK/v5/mcpacket` | 1.21.11 클라이언트 전용 엔티티·파티클·사운드 패킷 조립 |
| `github.com/CraftGO-Project/CraftGO-CDK/v5/proto/coremodule/v1` | CoreModule ↔ CoreServer gRPC 규격 (CoreServer도 이것을 씀) |

사용법 전체: CoreServer 레포 [docs/coremodule-guide.md](https://github.com/CraftGO-Project/CraftGO-CoreServer/blob/main/docs/coremodule-guide.md),
AI용 요약 [docs/SKILL-COREMODULE.md](https://github.com/CraftGO-Project/CraftGO-CoreServer/blob/main/docs/SKILL-COREMODULE.md). 새 모듈은 CraftGO-ModuleTemplate에서 시작합니다.

## 받기

비공개 레포라 한 번만: `go env -w GOPRIVATE=github.com/CraftGO-Project/*`, `gh auth login`, `gh auth setup-git`.

```bash
go get github.com/CraftGO-Project/CraftGO-CDK/v5@latest   # CDK 5의 최신
```

## 판 (D82)

- 태그 `vN.M.P`. **N = CoreModule API 번호** = import 경로의 `/vN` ("CDK 5" = API 5).
- M(새 기능)·P(고침)는 **CoreServer를 바꾸지 않는** CDK만의 판입니다. 운영 CoreServer는 그대로 두고 모듈만 새 CDK로 다시 빌드합니다.
  편의 기능은 CoreServer가 이미 주는 기본 통로(패킷, 플레이어 조작, Redis, RESR, 모듈 호출, 패널 탭)를 CDK 안에서 조합해 만듭니다.
- N은 CoreServer에 새 기본 통로(gRPC)가 꼭 필요할 때만 오릅니다. 그때 go.mod의 module 줄이 `/v(N+1)`이 되고 모듈은 import 경로를 바꿉니다
  (`sed -i 's#CraftGO-CDK/v5#CraftGO-CDK/v6#g'`). 옛 N으로 만든 모듈은 새 CoreServer에서도 그대로 돕니다.
- 모듈은 **운영 CoreServer의 API 이하인 N**을 씁니다. 웹패널 모듈 카드에 모듈마다 빌드된 CDK가 보이고, 범위 밖이면 경고가 뜹니다.

## 고치는 사람

- `go vet ./... && go test ./...`. 테스트가 `coremodule.API`와 go.mod의 `/vN`이 같은지 봅니다.
- gRPC 규격(`proto/coremodule/v1/coremodule.proto`)을 바꾸면: `protoc --go_out=. --go_opt=paths=source_relative --go-grpc_out=. --go-grpc_opt=paths=source_relative proto/coremodule/v1/coremodule.proto`,
  그리고 CoreServer가 그 RPC를 구현해야 하므로 **N을 올리는 일**입니다(CoreServer `internal/modules.API`도 같이).
- 내기: `tools/release.sh`(다음 태그 보기) → `tools/release.sh minor` 또는 `patch`. 태그를 밀면 Actions가 확인하고 릴리스 "CDK N.M.P"를 만듭니다.
- 로고: `logo` 워크플로가 태그마다 맨 위 로고를 다시 그려 main에 커밋합니다. 기본은 큰 번호만("CDK 5"). 큰 업데이트를 소수점으로 낼 때는
  `tools/release.sh minor --logo`(태그 메시지에 `logo: 5.5`)로 "CDK 5.5"를 찍고, 아무 때나 Actions → logo → Run workflow에 번호를 넣어도 됩니다.
  손으로는 `python3 tools/logo/gen.py 5.5`(PNG는 `rsvg-convert`가 있을 때). 로고는 두 가지: 풀네임 `assets/CDK-logo-full*`(이 README 맨 위),
  짧은 `assets/CDK-logo*`("CDK 5", 배지·작은 자리·다른 레포에서 가리킬 때). 숫자 글리프는 `tools/logo/{full,short}/glyphs.json`(프로젝트 주인의 0~9 로고), 점은 글자 획 굵기의 네모.
- 공개 함수를 더하거나 바꾸면 CoreServer `docs/coremodule-guide.md`·`docs/SKILL-COREMODULE.md`를 같이 고칩니다.

기록: 2026-12-15 CoreServer 레포 `sdk/`에서 기록째 옮겨 왔습니다(`git subtree split`).

## 라이선스

[CraftGO License](LICENSE): CraftGO에서만 쓸 수 있고, 이것으로 다른 플랫폼이나 생태계를 만들 수 없습니다. 활용한 프로그램의 이름은 `CraftGO-`로 시작해야 합니다. MIT 문구를 바탕으로 했지만 오픈소스 라이선스는 아닙니다.
