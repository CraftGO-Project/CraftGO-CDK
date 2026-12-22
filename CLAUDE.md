# CraftGO-CDK

CoreModule(Go)이 임포트하는 CDK(CraftGO Core Development Kit, CraftGO-Docs D82). 설명·판 규칙은 [README.md](README.md).

- 기본 브랜치 `main`, 프로젝트 주인은 PR 없이 바로 푸시. 다른 사람은 포크해 PR (CraftGO-Docs CONTRIBUTING.md 3절).
- 판: 태그 `vN.M.P`, N = `coremodule.API` = go.mod `/vN`. CDK만 바뀌면 M·P만 올립니다. CoreServer를 바꿔야 하는 일(새 gRPC)은 N을 올리는 일이니 먼저 CDK 안에서 기존 통로로 되는지 따집니다.
- `proto/`를 바꾸면 생성 코드를 같은 커밋에 넣고, CoreServer `internal/modules`(구현, `API`)와 `docs/coremodule-guide.md`·`docs/SKILL-COREMODULE.md`도 고칩니다.
- 마인크래프트 1.21.11 고정(`mcpacket`). 다른 버전 분기 없음.
- 검사: `go vet ./... && go test ./...`. 릴리스: `tools/release.sh minor|patch`.
- 화면을 만들기 전에: [DESIGN.md](DESIGN.md)가 가리키는 CraftGO-DesignSystem의 디자인 기준 (배치, 탭과 팝업, 색, 아이콘)
