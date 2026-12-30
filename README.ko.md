[English](README.md)

# why-hwp

한글 문서(HWP / HWPX)를 Windows, Linux, macOS 에서 다루는 명령줄 도구입니다. 실행 파일 하나로 돌아가며 Python, Java 같은 런타임이 필요 없습니다.

> **상태: 개발 초기.** 아래 명령은 동작하고 Windows 와 Linux 에서 시험했지만, 1.0 전까지 옵션과 명세 형식이 바뀔 수 있습니다.

## 왜 HWP 인가

이름은 한숨에서 왔습니다. 한글 문서를 스크립트로 만져 본 사람이라면 한 번쯤 해 봤을 그 말, "왜... 하필 HWP 야?" 고를 수는 없습니다. 보고서도 서식도 제출물도 HWP 로 오고, HWP 로 돌려보내야 합니다. 그래서 why-hwp 는 그만 묻고 그냥 다룹니다. 어느 OS 에서든, 스크립트 한 줄로.

스크립트로 HWP 문서를 고치려면 보통 둘 중 하나가 필요합니다.

- Windows 에 한컴오피스를 깔고 COM 자동화로 호출
- Python 이나 Java 라이브러리를 쓰기 위해 런타임부터 설치

why-hwp 는 Go 로 작성해 플랫폼마다 실행 파일 하나로 빌드합니다. 파일을 복사할 수 있는 곳이면 같은 도구가 그대로 돌아갑니다.

## 목표

- **HWPX** 문서를 직접 읽고 고칩니다 (HWPX 는 XML 파일을 묶은 zip 이라 모든 플랫폼에서 됩니다)
- 원래 서식을 유지합니다. 문서에 이미 있는 문단·글자 모양을 그대로 씁니다
- 고친 내용을 **변경 추적**으로 남겨, 한글의 검토 화면에서 보이게 합니다
- 그림은 들어갈 영역에 맞는 가장 높은 해상도로 넣습니다
- 기존 메모와 다른 사람이 쓴 내용은 건드리지 않습니다
- 내장 엔진으로 모든 플랫폼에서 한컴오피스 없이 HWP·HWPX 를 HWP, HWPX, PDF, UTF-8 텍스트로 변환합니다 (Windows 에서는 한컴오피스로 변환할 수도 있습니다)

## 지원 플랫폼

| OS | 아키텍처 |
|----|----------|
| Windows | amd64, arm64 |
| Linux | amd64, arm64 |
| macOS | amd64, arm64 |

모든 명령이 모든 플랫폼에서 됩니다. `convert -engine hancom` 만 한컴오피스가 설치된 Windows 가 필요합니다.

Windows 에서는 MSYS 식으로 쓴 경로(Git Bash·MSYS2 셸이 쓰는 `/c/dir/file.hwp`)를 경로 인자와 경로 플래그(`-o`, `-spec`, `-orig` 등)에서 `C:\dir\file.hwp` 로 읽습니다. 다른 플래그 값은 받은 그대로 둡니다. Git Bash 는 why-hwp 를 띄우기 전에 이런 경로처럼 보이는 인자를 스스로 바꾸므로 `-author /c/name` 은 `C:/name` 으로 넘어오고, why-hwp 는 이를 알 수 없습니다. 그런 값을 그대로 넘기려면 명령 앞에 `MSYS2_ARG_CONV_EXCL='*'`(또는 `MSYS_NO_PATHCONV=1`)를 붙여 실행합니다. 경로는 why-hwp 가 직접 바꾸므로 그래도 열립니다.

## 명령

### text

```sh
why-hwp text [-format plain|json] [-view accepted|original|markup] <파일>
```

`.hwpx`·`.hwp`·`.docx` 의 글을 한 줄에 한 덩어리씩 `<위치><TAB><글>` 로 출력합니다. 위치로 문서 안의 자리를 다시 찾을 수 있습니다. `s0/p12` 는 0번 구역의 12번 문단이고, `s0/p3/t0/r1/c2` 는 3번 문단에 있는 첫 표의 1행 2열입니다. 문단이 여러 개인 칸은 문단마다 한 줄씩 나옵니다(`s0/p3/t0/r1/c2/p0`, `s0/p3/t0/r1/c2/p1`, ...). 문단이 하나인 칸은 칸 위치로 한 줄입니다. 이 위치들이 `apply` 가 받는 위치입니다. 글상자 안의 글은 글상자가 놓인 문단의 글에 넣지 않고, 그 문단 뒤(문단에 표가 있으면 표의 칸들 뒤)에 따로 한 줄로 나옵니다. 위치는 그 문단의 loc 에 `#box` 를 붙인 것이고(`s0/p12#box`), 글상자 문단 사이는 `\n` 입니다. `#box` 줄은 읽기 전용입니다. `apply` 는 글상자 안의 글을 고치지 않습니다. 메모 내용, 머리말·꼬리말, 각주·미주, 캡션은 넣지 않습니다. 메모는 `info`, 나머지는 `inspect` 가 보여줍니다.

변경 추적이 있는 문서는 `-view` 로 보는 모습을 고릅니다. `accepted`(기본)는 변경을 모두 수락한 글로, 줄바꿈과 공백을 빼면 한글이 TXT 로 저장하는 글과 같습니다. `original` 은 변경을 모두 거절한 글이고, `markup` 은 둘 다 보여 주며 넣은 글을 `[+글+]`, 지운 글을 `[-글-]` 로 표시합니다(문단 나눔이 바뀌었으면 표시 안에 `\n` 으로 나옵니다). 위치는 보기에 따라 바뀌지 않습니다. 지운 문단과 넣은 문단을 포함해 저장된 문단 순서대로 번호를 매기므로 `apply` 가 받는 위치와 같습니다. 다른 보기에만 있는 문단은 줄이 없고, 보기에서 문단 나눔이 없어진 문단은 같은 구역이나 같은 칸의 다음 문단과 합쳐서 보여 줍니다. 보기는 `.hwpx`, `.hwp`(넣음·지움 범위 태그. 한글이 ViewText 스트림을 저장했으면 거기서 읽음), `.docx`(`w:ins`, `w:del`, `w:moveFrom`, `w:moveTo`)에서 됩니다. `.hwp` 는 내장 엔진이 바꾼 `.hwpx` 와 같은 위치와 보기를 냅니다.

### info

```sh
why-hwp info [-format plain|json] [-view accepted|original|markup] <파일>
```

구역·문단 수, 표와 그 크기, `(A)`·`(A/B)` 같은 담당 표기와 나온 위치, 메모, 교정 부호, 변경 추적, 스타일, 그림을 보여줍니다. 담당 표기는 `-view`(기본 `accepted`)의 글에서 셉니다. 변경 추적이 있으면 그 수 아래에 보기를 적습니다.

메모 줄은 작성자와 날짜로 끝납니다. 변경 추적 수 아래에는 작성자마다 한 줄씩, 그 사람이 넣은 곳과 지운 곳의 수, 처음과 마지막 날짜를 적습니다. 글에 표시가 남은 변경만 세므로 작성자별 수를 더하면 변경 추적 수와 같고, 이전 편집이 문서의 변경 목록에 남긴 항목은 세지 않습니다. `-format json` 에서는 `memos` 각 항목의 `author`·`date` 와 `changeAuthors` 입니다. `.hwp`·`.hwpx` 의 날짜는 UTC(`2026-01-02T03:04:05Z`)입니다. `.hwp` 는 변경한 시각을 시간대 없이 저장하므로, 한글처럼 why-hwp 를 실행하는 PC 의 현지 시각으로 읽습니다. `Z` 가 없는 날짜는 메모를 단 PC 의 현지 시각입니다. `.docx` 의 날짜는 저장된 그대로입니다. 교정 부호(한글의 [검토 > 교정 부호])는 `.hwpx` 와 `.hwp` 에서 읽습니다. 한 줄에 부호가 시작하는 문단이나 칸, 종류, 부호가 덮은 글을 적고, 부호에 딸린 글이 있으면 `->` 뒤에 적습니다. 종류는 `space`(띄움표), `insert`(넣음표), `punct`(부호 넣음표), `join`(붙임표), `delete`(지움표), `replace`(고침표)입니다. 그 밖의 부호는 파일에 적힌 종류 이름을 소문자로 보여 주고(`line`, `lineattach`, `transfer` 등), 띄움표 계열인데 why-hwp 가 모르는 번호면 `sign` 과 명령을 보여 줍니다. `-format json` 에서는 `proofMarks` 에 들어갑니다. 글상자·머리말·꼬리말·각주 안의 부호는 목록에 나오지 않습니다.

`text`·`info` 는 `.hwp`(HWP 5.0 바이너리)도 읽고, 같은 문서의 `.hwpx` 와 같은 위치 표기를 냅니다. 암호·DRM·배포용 문서는 복호하지 않고 에러(종료 코드 1)로 끝냅니다.

XML 요소가 1024 겹보다 깊게 중첩된 `.hwpx`·`.docx` 는 에러(종료 코드 1)로 끝냅니다. 표 안의 표로 치면 170 겹쯤입니다. `apply` 와 `extract` 도 같습니다. 압축을 푼 크기가 256MiB 를 넘는 부분이 있거나, XML 이나 HWP 레코드가 모두 합쳐 512MiB 를 넘거나, 문단이 1048576개를 넘거나, manifest 에서 두 섹션이 같은 id 를 쓰는 문서도 에러로 끝냅니다. 문서 글에 든 제어 문자는 터미널이 명령으로 받아들일 수 있어 `\u001b` 처럼 바꿔 출력합니다.

### inspect

```sh
why-hwp inspect [-format plain|json] [-timeout 10m] <파일.hwp|파일.hwpx>
```

`text` 가 빼는 글과 쪽을 보는 사람 눈에 안 보이는 글을 보여줍니다. 문서를 공개하거나 다른 프로그램에 넘기기 전에 확인할 때 씁니다.

| 줄 | 보여주는 것 |
|----|-------------|
| `notes` | 머리말·꼬리말·각주·미주·캡션·숨은 설명의 글 |
| `personal` | 주민등록번호, 카드 번호, 전화번호(하이픈이 있는 휴대전화와 02), 이메일 주소. 본문과 위 `notes` 의 글에서 찾고 값은 `*` 로 가립니다. 주민등록번호와 카드 번호는 검증 숫자가 맞는 것만 냅니다 |
| `hidden` | 배경과 같은 색이거나 1pt 보다 작은 글 |
| `instructions` | AI 나 프로그램에 내리는 지시처럼 읽히는 글(예: 앞의 지시를 무시하라는 글)과 그 확신 정도 |

각 줄은 그것이 든 최상위 문단의 위치로 시작하고, 번호는 `text` 와 같습니다. 정해진 규칙으로 찾으므로 놓치는 것이 있습니다. 목록이 비었다고 문서가 깨끗하다는 뜻은 아닙니다. 메모는 `info` 가 보여주고, 그림 속 글자는 어느 명령도 못 봅니다. 변경 추적으로 지운 글은 `text -view original` 에 나옵니다. 무엇이 나오든 종료 코드는 0 입니다. 내장 엔진으로 읽으므로 처음 실행할 때 `convert` 처럼 엔진을 컴파일합니다.

### apply

```sh
why-hwp apply -spec edits.json -o out.hwpx -author 이름 [-date RFC3339] [-no-track] [-timeout 10m] [-force] in.hwpx|in.hwp
```

명세의 편집을 변경 추적으로 남긴 HWPX 사본을 만듭니다(`-no-track` 이면 추적 없이 고칩니다). 위치는 입력을 `why-hwp text` 로 읽었을 때의 loc 이고, 모든 연산이 입력 기준 번호를 씁니다. 문단이 여러 개인 칸은 `text` 가 보여 주는 대로 문단 위치(`s0/p3/t0/r1/c2/p1`)로 가리킵니다. 칸 위치만 주면 그 칸의 첫 문단입니다. `#box` 위치(글상자 안의 글)는 거절합니다. apply 는 글상자 안의 글을 고치지 못하고, 글상자가 놓인 문단 자체의 글만 고칩니다. 연산: `set_text` {loc, text}, `replace` {loc, find, with, all}, `insert_after` / `insert_before` {loc, paras:[{text, like}]}, `delete` {loc}, `add_memo` {loc, text, find 또는 reply_to}, `delete_memo` {loc, find}, `image` {after 또는 loc, src(PNG), width_mm, like}, `insert_row` {loc, count 또는 rows}, `proof_mark` {loc, mark, find, text, all}, `delete_proof_mark` {loc, mark, find, all}. 새 문단은 `like`(없으면 `loc`) 문단의 문단·스타일 모양을 따릅니다. 글자 모양은 한컴오피스에서 Enter 로 문단을 나눌 때와 같게 고릅니다. `insert_after` 와 뒤에 넣는 `image` 는 `loc` 의 끝(마지막 run), `insert_before` 는 `loc` 의 첫 글자 모양입니다. `like` 를 주면 `like` 에서 글이 있는 첫 run 의 모양입니다. `set_text`, `insert_after`, `insert_before` 는 `char_shape` 도 받습니다. 위치를 주면 새 글이 그 위치의 글자 모양(글이 있는 첫 run 의 모양)을 대신 씁니다(`set_text` 는 글이 들어가는 run 이 이미 그 모양이 아니면 따로 run 을 만듭니다). 문서에 이미 있는 글자 모양만 이렇게 쓸 수 있습니다. `add_memo` 는 `-author` 의 이름과 `-date` 시각으로 메모를 답니다(`-no-track` 이어도 `-author` 가 필요합니다). 예: `{"op": "add_memo", "loc": "s0/p7", "find": "6월", "text": "이 달이 맞나요?"}`. 메모는 `find` 에 달리고, `find` 는 입력 문단의 글에 꼭 한 번 나와야 합니다. `find` 가 없으면 문단의 글 전체에 달립니다. `text` 의 줄마다 메모 안의 문단이 됩니다. 다른 연산이 그 글을 바꾸면 메모는 새 글에도 걸립니다. 그 글이 모두 지워지거나, 문단에 글이 없거나, 이미 메모가 걸린 글이거나, 링크의 중간에서 시작하거나 끝나면 오류입니다. `why-hwp info` 가 `loc` 에 적은 메모의 글 일부를 `reply_to` 로 주면 그 메모의 답글이 됩니다. 답글에 단 답글은 한글처럼 맨 위 메모의 답글이 됩니다. 메모는 변경 추적 없이 들어가고, 요약에 더한 수가 나옵니다. `delete_memo` 는 메모를 지웁니다. `loc` 은 `why-hwp info` 가 그 메모를 적은 문단이고, 그 문단에 메모가 여럿이면 메모 글의 일부인 `find` 로 고릅니다. 한글은 변경 추적을 켠 상태에서도 메모 삭제를 변경 추적으로 남기지 않으므로 apply 도 그렇게 합니다. 메모는 그냥 지워지고, 변경을 거절해도 되살아나지 않으며, `verify -orig` 는 `-allow` 파일에 `memo:위치` 로 적지 않으면 사라진 메모로 보고합니다. apply 가 출력하는 요약에 지운 메모 수와 추적 없이 지웠다는 것이 나옵니다. `insert_row` 는 표의 `loc` 행 아래에 행을 넣습니다. `loc` 은 표 위치에 행 번호를 붙인 것(`s0/p4/t0/r1`)입니다. `count` 를 주면 빈 행을 그 수만큼, `rows` 를 주면 항목마다 한 행을 넣고, 항목은 새 칸에 넣을 글을 왼쪽부터 적은 목록입니다. 예: `{"op": "insert_row", "loc": "s0/p4/t0/r1", "rows": [["1", "이름", "2026.01.02"]]}`. 한글에서 아래쪽에 줄을 추가할 때처럼 새 행은 그 행에서 끝나는 칸들의 속성·너비·테두리와 첫 문단의 모양을 따르고, 칸마다 문단 하나(`rows` 로 글을 주지 않으면 빈 문단)를 가지며, 높이는 그 행의 높이입니다. 그 행 아래로 이어지는 병합 칸은 새 행에 칸을 만들지 않고 새 행만큼 길어집니다. 그래서 병합된 행들의 마지막 행 아래에 넣으면 칸이 다 있는 행이 됩니다. `rows` 의 항목은 새 칸 수만큼 글을 가져야 하고, 다르면 오류에 그 열들이 나옵니다. 위치는 입력 기준이라 뒤의 연산이 새 칸을 가리킬 수 없으므로, 새 칸은 `rows` 로 채웁니다. 한글은 변경 추적을 켠 상태에서도 행 추가를 변경 추적으로 남기지 않으므로 apply 도 그렇게 합니다. 변경을 모두 거절하면 행은 빈 채로 남고, `rows` 로 넣은 글은 추적된 삽입입니다. 요약에 넣은 행 수와 추적 없이 넣었다는 것이 나옵니다. `proof_mark` 는 글을 그대로 두고 교정 부호를 넣습니다. `space`(띄움표), `insert`(넣음표), `punct`(부호 넣음표)는 `find` 바로 뒤에 들어가고, `join`(붙임표), `delete`(지움표), `replace`(고침표)는 `find` 를 덮습니다. `insert`, `punct`(한 글자), `replace` 는 거기에 쓸 글을 `text` 로 받습니다. 예: `{"op": "proof_mark", "loc": "s0/p2", "mark": "replace", "find": "몇일", "text": "며칠"}`. `find` 는 `all` 이 true 가 아니면 한 번만 나와야 하고, 메모나 다른 필드 범위의 일부만 걸치게 덮을 수는 없습니다. `delete_proof_mark` 는 `loc` 에서 시작하는 부호를 지우고 덮인 글은 남깁니다. 여럿이면 `mark`(`info` 가 보여 주는 종류)와 `find`(덮은 글이나 딸린 글의 일부)로 고르고, `all` 이면 맞는 것을 모두 지웁니다. `loc` 없이 `all` 을 주면 글상자·머리말·꼬리말·각주를 뺀 문서 전체에서 지웁니다. 교정 부호는 변경 추적이 아니라 필드라서 변경을 거절해도 없어지지 않습니다. 요약에 넣은 수와 지운 수가 나옵니다. 고치지 않은 문단은 바이트 그대로 두고, 다른 메모는 지키며, PNG 는 손대지 않고 넣습니다. `.hwp` 입력은 내장 엔진으로 임시 폴더에 HWPX 를 만든 뒤 그 사본을 고칩니다. 이 사본에는 `convert` 처럼 변경 추적과 메모가 옮겨지므로, 출력에는 `.hwp` 의 변경 추적과 새 변경이 함께 들어 있습니다. 출력은 늘 `.hwpx` 이고, 위치는 `.hwp` 파일을 `why-hwp text` 로 읽었을 때의 loc 입니다. 변환에서 문서의 일부가 빠질 수 있어서 apply 가 stderr 로 알려 주므로, 결과를 `why-hwp verify -orig in.hwp out.hwpx` 로 확인합니다. 출력의 변경 추적이 입력의 수와 이번 편집이 더한 수의 합보다 적으면(`info` 가 세는 방식으로 셉니다) 출력을 쓰지 않고 종료 코드 1 로 끝납니다. 메시지에 기대한 수, 그 두 부분, 출력의 수가 나옵니다. 암호·DRM·배포용 문서는 `text` 처럼 변환 전에 거부합니다. `-timeout` 은 실행 전체의 시간 상한입니다. 예시: [`testdata/apply/spec.json`](testdata/apply/spec.json).

패키지 안의 미리보기 글과 그림은 고치기 전 문서를 보여 주므로, 사본에는 미리보기 글을 비우고 미리보기 그림을 넣지 않습니다. 한글이 저장할 때 다시 만듭니다. `-no-track` 으로 고쳐 쓰이지 않게 된 그림·OLE 개체·차트도 패키지에서 빼고, 제목이 지운 글과 같으면 제목도 비웁니다. 문서 이력(`DocHistory/`, 문서 안에 저장한 이전 버전)은 그대로 두므로 옛 글이 남아 있을 수 있습니다. 고치기 전부터 문서가 쓰지 않던 파일도 그대로 둡니다.

### verify

```sh
why-hwp verify [-orig 원본] [-allow locs.txt] [-banned words.txt] [-ignore-case] [-view accepted|original|markup] [-format plain|json] <파일>
```

문서를 넘기기 전에 확인합니다. `.hwpx`, `.hwp`, `.docx`, `.md`, `.txt` 를 읽고, md 와 txt 는 줄 단위로 `l1`, `l2`, ... 위치를 붙입니다. `-orig` 를 주면 바뀐 블록, 추가된 블록("added 2 after original s0/p7" 처럼), 삭제된 블록을 보여 줍니다. 원본의 메모, 교정 부호, 표, 그림, 변경 추적이 사라졌거나, 메모의 필드 끝이 없어졌거나, 표가 작아졌으면 위반입니다. `-allow`(한 줄에 위치 하나, `s0/p4/t0/*` 는 접두사 일치, `s0/p4/t0/r1/c2` 같은 칸 위치는 그 칸의 문단들도 포함)를 주면 목록 밖의 변경은 위반입니다. 그 파일에 `memo:위치`(위치는 같은 방식으로 맞춥니다) 줄을 넣으면 원본의 그 위치에 있던 메모가 사라져도(apply 의 `delete_memo` 처럼) 위반이 아닙니다. 메모는 남았는데 필드 끝만 없어진 것은 여전히 위반입니다. `proof:위치` 줄은 그 위치의 교정 부호가 사라져도 위반으로 세지 않게 합니다. 필드 시작이나 필드 끝이 변경 추적 삭제 안에 든 메모는 사라진 메모로 셉니다. 한글은 그 삭제를 수락하면 메모를 통째로 지웁니다. 변경은 `text` 가 출력하는 위치 그대로 보고하므로, 문단이 여러 개인 칸은 문단별로 비교하고 글상자 안의 글은 `#box` 블록으로 따로 비교합니다. 금지어(`-banned`, 한 줄에 하나, `#` 주석, `re:` 는 정규식)와 em dash 는 위반이고, en dash 와 원본에 없던 숫자는 경고입니다. 위반이 있으면 종료 코드 1, 없으면 0, 사용법 오류나 파일을 못 읽으면 2 입니다. 두 문서 모두 `-view`(기본 `accepted`, `text` 참고)로 읽으므로, 변경 추적이 있는 hwpx·docx 는 지운 글을 빼고 넣은 글을 새 글로 비교합니다. 어느 보기로 읽었는지는 notes 에 나옵니다. 변경 추적이 있는 hwp 도 같습니다.

### spell

```sh
why-hwp spell [-format plain|json] [-view accepted|original|markup] [-ignore 낱말목록.txt] [-spec 고칠것.json [-force]] <파일>
```

자주 틀리는 맞춤법과 띄어쓰기를 찾습니다. `verify` 가 읽는 파일(`.hwpx`, `.hwp`, `.docx`, `.md`, `.txt`)을 읽고, md 의 코드·HTML 태그·링크 주소는 건너뜁니다. **정해 둔 규칙으로만 찾습니다. 사전이 없고 문장의 뜻을 읽지 않으므로 한글의 맞춤법 검사를 대신하지 않으며, 한글이 찾는 것을 많이 놓칩니다.** 다른 문장에서는 맞는 말(낫다를 낳다로, 로서를 로써로 쓴 것), 이름, 규칙에 없는 오타는 찾지 못합니다. 나온 것이 없다고 틀린 곳이 없는 것은 아닙니다. 규칙은 어문 규범(한글 맞춤법, 표준어 규정, 외래어 표기법)을 따르고, 틀린 표기(됬, 몇일, 갯수, 할께), 꼴만 보고 정해지는 되/돼와 안/않, 률/율, 띄어쓰기(할수있다, 하는것, 진행중, 볼때), 외래어(메세지, 컨텐츠), 겹친 낱말·조사·문장 부호, 부호 앞 공백, 짝 없는 괄호를 봅니다.

한 줄에 위치, 단계, 틀린 말과 고칠 말, 이유를 탭으로 나누어 냅니다. `error` 는 규범에 어긋난 것이고, `check` 는 틀린 때가 많지만 이름이나 분야의 말, 일부러 쓴 것이면 맞을 수 있어 사람이 정해야 하는 것입니다. 문장 안의 수식과 그림은 글에 들어 있지 않아서 그 앞뒤가 틀린 것처럼 보일 수 있습니다. `-ignore` 는 그대로 둘 낱말 목록입니다(한 줄에 하나, `#` 주석). 그 낱말 안에 있거나 그 낱말을 품은 지적은 내지 않습니다. `-spec` 은 error 만(check 는 빼고) 고치는 `why-hwp apply` 용 스펙을 씁니다. apply 는 그것을 변경 추적으로 남깁니다: `why-hwp spell -spec fixes.json in.hwpx` 다음에 `why-hwp apply -spec fixes.json -o out.hwpx -author 이름 in.hwpx`. `-spec` 은 accepted 보기의 `.hwpx` 와 `.hwp` 에만 쓸 수 있고, `-force` 는 있는 스펙 파일을 덮어씁니다. apply 가 글상자를 고치지 못하므로 글상자(`#box`)의 error 는 스펙에 넣지 않고, 뺀 것은 stderr 에 적습니다. 고칠 것이 없으면 스펙 파일을 만들지 않습니다. error 가 있으면 종료 코드 1, 없으면(check 는 있어도) 0, 사용법 오류나 파일을 못 읽거나 못 쓰면 2 입니다.

### convert

```sh
why-hwp convert [-to hwp|hwpx|pdf|txt] [-o 출력] [-engine builtin|hancom] [-timeout 10m] [-force] <입력.hwp|입력.hwpx|입력.docx>
```

문서를 HWP, HWPX, PDF, UTF-8 텍스트로 변환합니다. 형식은 `-to` 로 주거나 `-o` 의 확장자에서 정합니다. `-o` 가 없으면 입력 경로에서 확장자만 바꿔 쓰고, 출력이 입력 파일 자신이면 거부합니다. 출력 파일이 이미 있으면 `-force` 없이는 덮어쓰지 않습니다. 실행 중에 다른 실행이 같은 파일을 먼저 써도 덮어쓰지 않고, 나중 것이 `already exists` 오류로 끝납니다. `apply`, `render`, `extract` 도 같습니다. `-timeout` 은 변환 한 번의 시간 상한입니다 (기본은 내장 엔진 10m, `-engine hancom` 120s).

HWP 와 HWPX 사이에서 내장 엔진은 변경 추적과 메모를 지킵니다. HWP 에서 HWPX 로는 넣은 글, 지운 글, 그 작성자와 시각, 문서에 이미 기록된 글자 모양·문단 모양 바뀜, 메모를 한컴오피스 2024 가 쓰는 대로 씁니다. 변경 추적이 500건, 80건(변경 기록 229개, 30개) 든 공개 표본 문서 둘에서 결과 HWPX 의 `text -view markup` 은 같은 HWP 를 한글이 HWPX 로 저장한 것과 같습니다. HWPX 에서 HWP 로는 HWP 레코드로 쓰므로, 한글이 HWP 를 변경 추적과 함께 열고 지운 글이 보통 글로 바뀌지 않습니다. 문서에 있는 변경 추적을 지킬 뿐 새로 만들지는 않습니다.

HWP·HWPX 출력은 입력과 출력의 변경 추적을 `info` 가 세는 방식으로 셉니다. 본문에 표시된 넣음·지움 가운데 글이나 개체, 문단 나눔을 덮는 것을 세고, 머리 부분의 변경 기록은 세지 않습니다. 한글은 종류·작성자·시각이 같은 변경 기록을 저장할 때 하나로 합칩니다. 출력 쪽이 적으면 출력을 남기지 않고(`-force` 로 덮어쓰려던 기존 출력 파일은 그대로 둡니다) 종료 코드 1 로 끝나므로, 변경 추적이 조용히 빠지는 일은 없습니다. 그런 출력을 남기는 옵션은 없습니다. 교정 부호도 세지만 부호는 글을 바꾸지 않으므로, 줄었으면 출력을 쓰고 몇 개가 빠졌는지 stderr 에 경고합니다. `apply` 도 `.hwp` 를 변환할 때 같은 경고를 냅니다. 내장 엔진은 HWP 와 HWPX 사이에서 모든 종류를 옮기지 못합니다. `apply` 가 넣는 부호 가운데 `delete` 와 `replace` 는 남고 `space`, `insert`, `punct`, `join` 은 빠지며, 글은 그대로 남습니다. `info` 가 못 읽는 HWP 3.0 파일과 배포용 문서는 내장 엔진으로 셉니다. 둘 다 셀 수 없는 입력은 내장 엔진이면 변환하지 않고(종료 코드 1), `-engine hancom` 이면 출력을 확인하지 않았다는 경고를 stderr 에 내고 변환합니다.

기본(`-engine builtin`)은 why-hwp 안에 든 엔진으로 변환합니다. [rhwp](https://github.com/edwardkim/rhwp) 와 resvg 를 WebAssembly(WASI)로 컴파일해 [wazero](https://wazero.io) 로 실행하므로 모든 OS 에서 되고 다른 프로그램을 띄우지 않습니다. `.hwp` 와 `.hwpx` 를 읽고, `.docx` 는 오류를 내고 거부합니다. 처음 실행할 때 엔진을 컴파일하느라 몇 초(8코어 PC 에서 약 5초, 코어 8개까지와 메모리 약 0.9GB 사용) 걸리고, 그 결과를 사용자 캐시 폴더(`why-hwp/wazero`)에 두어 다음부터는 빨리 시작합니다. 이 폴더에는 지금 버전의 컴파일 결과만 남고, 그것이 만들어지면 다른 why-hwp 버전의 것은 지웁니다. `-timeout` 은 변환과, PDF 출력이면 글꼴 내려받기의 시간 상한입니다. 첫 컴파일 시간도 `-timeout` 에 들어가므로, 컴파일보다 짧은 `-timeout` 은 상한에 닿는 즉시 실패하고 컴파일이 끝나지 않았으니 다음 실행에서 다시 컴파일합니다. 첫 컴파일이 끝나기 전에 여러 개를 같이 돌리면 하나만 컴파일하고 나머지는 기다립니다. 캐시를 읽거나 쓸 수 없으면 캐시 없이 컴파일하고 경고를 냅니다. 입력은 먼저 임시 폴더에 복사해 그 사본만 읽고, 사본은 끝날 때 지웁니다. 도중에 멈춰도 지웁니다.

PDF 는 한글이 인쇄한 것과 똑같지 않은 근사입니다. 쪽 배치를 rhwp 가 직접 하므로 줄바꿈과 위치가 다를 수 있고, 문서의 글꼴이 없을 때 특히 그렇습니다. 문서가 쓰는 글꼴이 설치돼 있으면 더 가까워집니다. 같은 글꼴이 있는 PC 에서 한글 2024 가 인쇄한 것과 18개 시험 문서로 비교하면 15개가 맞았습니다. 13개는 모든 낱말이 같은 쪽에서 1pt 안에 놓였고, 한글의 PDF 에 글자 없이 그림으로만 그려진 2개(차트, 워터마크)는 쪽 그림을 비교해 맞았습니다. 2쪽 모아 찍기로 설정된 문서는 모든 쪽이 A4 세로이면 한글이 인쇄하듯 가로 한 장에 두 쪽이 나란히 놓인 PDF 가 됩니다. 같은 비교에서 엔진이 쓴 HWP·HWPX 파일은 18개 모두 한글로 인쇄했을 때 원본과 같았습니다.

글꼴은 PDF 출력에만 쓰입니다. HWP·HWPX·텍스트 출력은 글꼴을 읽지도 내려받지도 않으므로 글꼴이 있든 없든 같습니다. PDF 는 컴퓨터에 설치된 글꼴을 먼저 쓰고, 이 글꼴은 내려받거나 복사하지 않습니다. why-hwp 는 흔히 쓰는 글꼴 폴더를 읽습니다 (Windows: `%WINDIR%\Fonts`, `%LOCALAPPDATA%\Microsoft\Windows\Fonts`, 한컴오피스의 `Shared\TTF\All`·`Shared\TTF\Hwp`; macOS: `/System/Library/Fonts`, `/Library/Fonts`, `~/Library/Fonts`; Linux: `$XDG_DATA_HOME/fonts`(설정 안 했으면 `~/.local/share/fonts`), `~/.fonts`, `/usr/share/fonts`, `/usr/local/share/fonts`). 이 폴더 안의 심볼릭 링크도 따라갑니다. 폴더 밖의 글꼴 파일이나 폴더를 가리키는 링크가 있으면 그 대상이 든 폴더(폴더 링크면 그 폴더)도 읽으므로, NixOS 처럼 링크로 채운 폴더도 됩니다. 문서에 필요한데 설치돼 있지 않은 글꼴은 rhwp 의 공개 글꼴 목록에서 내려받아 why-hwp 에 고정한 SHA-256 과 맞춰 보고, 다르면 쓰지 않습니다. Times New Roman 은 재배포할 수 없어 이 목록에 없습니다. 설치돼 있지 않으면 글자 폭이 같은 Tinos 로 바꿔 그리므로, 줄이 Times New Roman 으로 그릴 때와 같은 자리에서 나뉩니다. Tinos 가 설치돼 있으면 그것을 쓰고, 없으면 보통·굵게·기울임·굵은 기울임 네 파일을 Google Fonts 저장소의 고정 커밋(`https://cdn.jsdelivr.net/gh/google/fonts@2fe1e8c6b137fb13041a7cfca6fdcd8a910ea4dc/ofl/tinos/`)에서 내려받아 why-hwp 에 고정한 SHA-256 과 맞춰 봅니다. Tinos 는 SIL Open Font License 1.1 을 따르며, 이 라이선스는 문서에 글꼴을 넣는 것을 허용합니다. Tinos 가 설치돼 있지도 캐시에 있지도 않은데 내려받지 않거나(`WHY_HWP_OFFLINE=1`) 받지 못하면 Times New Roman 은 다른 없는 글꼴과 같은 방식으로 대체됩니다. 지정한 글꼴이 모두 없는 글자는 rhwp 가 정한 대체 글꼴(Noto Serif CJK KR, Noto Sans CJK KR, Noto Sans Mono CJK KR)로 그리는데, 이 중 설치되지 않은 것이 있으면 rhwp 의 공개 글꼴 Noto Sans KR 을 함께 내려받아 그 자리에 씁니다. 그래서 이런 글자가 PDF 에서 빠지지 않습니다. `WHY_HWP_FONT_DIRS` 는 먼저 찾을 폴더를 더합니다 (Windows 는 `;`, 그 밖은 `:` 로 나눕니다). `WHY_HWP_SYSTEM_FONTS=0` 이면 시스템 폴더를 읽지 않으므로, 출력이 내려받은 글꼴과 `WHY_HWP_FONT_DIRS` 에만 달려 있게 됩니다. 내려받은 글꼴은 사용자 캐시 폴더(`why-hwp/fonts`)에 두고 다시 받지 않습니다. `WHY_HWP_OFFLINE=1` 이면 아무것도 내려받지 않고, 없는 글꼴을 stderr 경고로 알린 뒤 PDF 를 대체 글꼴로 만듭니다. 내려받기에 실패한 글꼴도 같게 처리하고 경고에 실패 이유를 적으며, 다음 실행에서 다시 내려받습니다. 어떤 글꼴을 어디서 받는지는 rhwp 의 목록과 위의 Tinos 규칙을 따르고, 각 글꼴은 그 제작자의 라이선스를 따릅니다. 사용자 캐시 폴더는 Linux 에서 `~/.cache`(또는 `$XDG_CACHE_HOME`), macOS 에서 `~/Library/Caches`, Windows 에서 `%LOCALAPPDATA%` 입니다.

`-engine hancom` 은 설치된 한컴오피스로 변환합니다 (Windows 전용. 다른 OS 에서는 "convert needs Windows with Hancom Office" 를 내고 끝납니다). `.docx` 도 읽고, PDF 는 한글이 인쇄한 그대로입니다. 한글은 창을 숨긴 채 임시 폴더의 복사본으로 작업하므로 파일 접근 허용을 묻지 않습니다. 이 명령이 띄운 한글만 닫고, 시간이 넘으면 그 프로세스만 끝냅니다. 이 명령이 띄운 한글이 어느 것인지 가릴 수 없으면 아무것도 끝내지 않고 오류에 PID 를 적습니다. `-engine hancom` 을 동시에 여러 개 돌리면 차례로 돕니다. 이미 열어 둔 한글 창은 건드리지 않습니다.

### render

```sh
why-hwp render [-pages 1-3] [-dpi 150] [-o 폴더] [-timeout 10m] [-force] <입력.hwp|입력.hwpx>
```

문서의 쪽을 내장 엔진으로 그려 쪽마다 PNG 하나를 만듭니다. `convert -to pdf` 가 그리는 방식 그대로 그립니다. 같은 쪽 SVG, 같은 글꼴, 같은 대체 글꼴 선택, 같은 굵게·기울임 합성을 쓰므로 줄바꿈·쪽 나눔·글꼴이 PDF 와 같습니다. 2쪽 모아 찍기로 설정된 문서도 PNG 는 쪽마다 하나씩 나옵니다 (PDF 는 한 장에 두 쪽을 놓습니다). `-pages` 는 쪽 번호와 범위를 쉼표로 나눠 받습니다 (`1-3`, `1,4,7-9`). 주지 않으면 모든 쪽을 그리고, 문서에 없는 쪽 번호는 오류입니다. `입력.hwp` 의 N쪽은 `-o` 폴더(없으면 만듭니다. 기본은 입력 파일의 폴더)에 `입력-pNNN.png` 로 씁니다. 쪽 번호는 세 자리로 0 을 채우고, 문서의 쪽 수가 더 많은 자릿수면 그 자릿수로 채웁니다 (1500쪽 문서의 12쪽은 `입력-p0012.png`). 같은 이름의 PNG 가 이미 있으면 `-force` 없이는 덮어쓰지 않고 아무것도 쓰지 않습니다. `-dpi`(기본 150)는 해상도입니다. A4 한 쪽이 150 dpi 에서 1240x1752 px 이고, dpi 를 두 배로 하면 크기도 두 배가 됩니다. 한 장은 한 변 20000px, 전체 1억 2천만 픽셀까지입니다. 글꼴은 `convert` 의 PDF 출력과 같이 찾고 내려받고 캐시에 둡니다 (`WHY_HWP_OFFLINE`, `WHY_HWP_FONT_DIRS`, `WHY_HWP_SYSTEM_FONTS` 포함, 위 설명 참고). `-timeout`(기본 10m)은 그리기와 글꼴 내려받기의 시간 상한입니다. 가는 선의 가장자리는 같은 쪽을 PDF 뷰어로 그린 것과 1픽셀 다를 수 있습니다. 둘이 쓰는 래스터라이저가 달라서입니다.

### extract

```sh
why-hwp extract -pages 1-3,7 -o 출력.hwpx [-timeout 10m] [-force] <입력.hwp|입력.hwpx>
```

고른 쪽만 담은 문서 사본을 씁니다. `-pages` 는 `render` 와 같은 형식으로 쪽 번호와 범위를 받고, 쪽 번호는 `render` 가 그리는 쪽 번호입니다. 내장 엔진이 문서를 쪽으로 나눠 쪽마다 어떤 문단·표 행·칸 안 문단이 놓이는지 알려 주고, 고른 쪽에 없는 것을 원본 XML 에서 지웁니다. 지우는 것은 변경 추적으로 남기지 않고, 남는 것은 바이트 그대로 둡니다. 고른 쪽에서 시작하거나 끝나는 문단은 통째로 남깁니다. 표는 고른 쪽에 있는 행과 반복되는 머리 행만 남깁니다. 병합 칸은 지워진 행만큼 줄고, 시작 행이 지워지면 첫 남는 행으로 옮겨집니다. 쪽에 걸친 칸은 고른 쪽에 보이는 칸 안 문단만 남기고, 보이는 문단이 없으면 빈 문단 하나만 남깁니다. 이렇게 문단을 지운 칸이 있는 행은 그 행 칸 높이를 칸 위아래 여백으로 줄입니다. 한글이 내용에 맞춰 늘리므로 지운 문단 자리에 빈 표 틀이 남지 않습니다. 그 행에 걸친 병합 칸은 행 높이의 합으로, 표 높이는 줄어든 행만큼 다시 적습니다. 구역 설정이 든 문단은 그 쪽을 고르지 않아도 남기되 내용을 비우고 쪽·단·머리말·꼬리말·쪽 번호 설정만 둡니다. 고른 쪽이 하나도 없는 구역은 지웁니다. 남는 내용이 가리키지 않는 BinData·Chart 파일(그림, OLE 개체, 포함된 글꼴, 차트)은 패키지에서 빼고 `Contents/content.hpf` 와 `META-INF/manifest.xml` 의 항목도 지웁니다. 지운 내용이 들어 있을 수 있는 다른 파일도 뺍니다. 미리보기 그림, 문서 이력, 지운 구역의 바탕쪽, `content.hpf` 에 없는 파일, 지운 내용에만 걸린 변경 추적 기록과 그 작성자가 그것입니다. 미리보기 글은 비웁니다. 제목·주제·설명·키워드도 그 글이 고른 쪽에 없으면 비웁니다. 문서의 작성자 이름과 날짜는 남깁니다. `content.hpf` 의 두 항목이 같은 파일을 가리키면 지운 내용만 쓰던 항목은 빼고, 남는 항목이 가리키는 파일은 그대로 둡니다. 요약에 뺀 파일 수와 압축된 크기를 적습니다. 메모·필드·변경 추적의 범위가 남는 문단에서 시작해 지워지는 문단에서 끝나면 (또는 그 반대면) 남는 쪽 끝도 지워 열린 채로 남는 것이 없게 하고, 요약에 그 수를 적습니다. 바뀐 문단과 지워진 문단 뒤의 문단은 줄 배치 캐시(linesegarray)를 지웁니다. 한글이 다시 만듭니다. `.hwp` 입력은 `apply` 처럼 먼저 임시 폴더에서 내장 엔진으로 HWPX 로 바꿉니다. 출력은 늘 `.hwpx` 입니다. 같은 이름의 출력 파일은 `-force` 없이는 덮어쓰지 않고, `-timeout`(기본 10m)은 엔진의 시간 상한입니다.

### svg2png

```sh
why-hwp svg2png [-width-mm N | -width-px N] [-dpi 600] [-trim] [-timeout 2m] [-o out.png] <in.svg>
```

SVG 를 문서에 들어갈 너비에 맞춘 PNG 로 만듭니다(기본 600 dpi, 높이는 SVG 비율대로). why-hwp 안에 든 resvg 로 그리므로 브라우저나 다른 프로그램이 필요 없고, 어느 PC 에서나 같은 PNG 가 나옵니다. 글자는 SVG 에 넣은 글꼴로만 그립니다. `<style>` 의 `@font-face` 에 `data:` URI 로 든 TrueType·OpenType 파일이 그것이고, `svgfont` 가 이렇게 넣습니다. 시스템에 설치된 글꼴은 쓰지 않으니 `svgfont` 를 먼저 돌립니다. `<text>` 가 있는데 넣은 글꼴이 없으면 글자 없이 그리고 stderr 에 경고를 냅니다. 풀 수 없거나 TrueType·OpenType 이 아닌(WOFF 등) 글꼴은 경고를 내고 건너뜁니다. `-trim` 은 흰 여백을 잘라냅니다. 너비를 주지 않으면 SVG 고유 크기(1인치 = 96px)를 씁니다. 출력은 한 변 20000px, 전체 1억 2천만 픽셀까지입니다. 처음 실행할 때 엔진을 컴파일하느라 몇 초 걸리고, 그 결과를 사용자 캐시 폴더(`why-hwp/wazero`, 지금 버전의 것만 남김)에 두어 다음부터는 빨리 시작합니다. `-timeout`(기본 2m)은 렌더의 시간 상한입니다. 첫 컴파일 시간도 `-timeout` 에 들어가므로, 컴파일보다 짧은 `-timeout` 은 상한에 닿는 즉시 실패하고 다음 실행에서 다시 컴파일합니다.

### svgfont

```sh
why-hwp svgfont [-regular font.ttf] [-bold font.ttf] [-family NAME] (-o out.svg | -w) <in.svg>
```

SVG 그림에 한글 폰트를 넣어, 그 폰트가 없는 PC 에서도 같게 보이게 합니다. `<text>`(안의 `<tspan>` 포함)에 쓴 글자만 넣습니다. 굵기마다 TrueType 부분 집합을 만들어 base64 로 `<defs>` 맨 앞의 `<style id="embedded-font">` 에 넣고, 모든 `font-family` 속성과 선언 맨 앞에 `'NAME'`(기본 `WhyHwpEmbed`)을 붙입니다. 그 요소나 가장 가까운 조상의 `font-weight` 가 bold 이거나 600 이상이면 굵은 폰트를 씁니다. 부분 집합의 name 테이블 이름도 `NAME` 과 Regular 또는 Bold(굵기 400 또는 700)로 바꾸므로, resvg 처럼 `@font-face` 를 무시하고 폰트 이름으로 찾는 렌더러도 이 폰트를 씁니다. 저작권·라이선스 이름은 그대로 둡니다. 이미 있는 `<style id="embedded-font">` 는 바꿔 넣으므로, 결과에 다시 돌려도 같은 파일이 나옵니다. base64 안에 클라우드 액세스 키처럼 보이는 부분(`AKIA` 와 영문·숫자 16자)이 생기면 커밋 훅이 비밀값으로 막기 때문에, 그 자리를 CSS 줄 이어쓰기(역슬래시와 줄바꿈)로 끊습니다. 폰트 데이터는 그대로입니다. stderr 에 굵기별로 폰트 파일, 글자 수, 부분 집합 크기를 보여 주고, 폰트에 없거나 빈 모양으로 나오는 글자를 알려 줍니다.

폰트는 TrueType(glyf 윤곽을 쓰는 `.ttf`)만 받습니다. CFF(`.otf`), 가변 폰트(`fvar` 표가 있는 것, 예: `NotoSansKR-VF.ttf`), 모음(`.ttc`), 라이선스가 넣기를 막는 폰트(OS/2 fsType 0x0002 비트)는 거절합니다. 굵기마다 플래그, `WHY_HWP_FONT_REGULAR` / `WHY_HWP_FONT_BOLD`, OS 폰트 폴더 검색 순서로 찾습니다. 검색하는 폴더는 Windows `%WINDIR%\Fonts`, `%LOCALAPPDATA%\Microsoft\Windows\Fonts`, Linux `/usr/share/fonts`, `/usr/local/share/fonts`, `~/.local/share/fonts`, `~/.fonts`(하위 폴더 포함), macOS `/Library/Fonts`, `~/Library/Fonts` 이고, 찾는 파일은 `NotoSansKR-Regular.ttf` / `NotoSansKR-Bold.ttf`, `NanumGothic.ttf` / `NanumGothicBold.ttf`, `NanumSquareR.ttf` / `NanumSquareB.ttf`, `malgun.ttf` / `malgunbd.ttf` 순서입니다. 마지막으로 why-hwp 폰트 캐시(사용자 캐시 폴더의 `why-hwp/fonts`, `convert` 가 내려받은 폰트를 두는 곳)를 봅니다. 캐시의 파일 이름은 폰트 이름이 아니므로, 여기서는 name 테이블의 패밀리 이름을 같은 순서(Noto Sans KR, NanumGothic, NanumSquare, Malgun Gothic)로, 굵기(400, 굵은 글꼴은 700)와 함께 맞춰 봅니다. rhwp 의 Noto Sans KR Bold 는 패밀리 이름이 Noto Sans KR Thin 으로 되어 있어 맞지 않습니다. 검색에서 나온 가변·CFF·넣기 제한 파일은 건너뜁니다. 아무것도 없으면 Google Fonts 저장소의 고정 커밋(`https://cdn.jsdelivr.net/gh/google/fonts@2fe1e8c6b137fb13041a7cfca6fdcd8a910ea4dc/ofl/nanumgothic/`)에서 나눔고딕(NanumGothic) Regular 또는 Bold 를 내려받아, why-hwp 에 고정한 SHA-256 과 맞춰 본 뒤 폰트 캐시의 `svgfont/NanumGothic-Regular.ttf` / `svgfont/NanumGothic-Bold.ttf` 에 둡니다. 다음부터는 캐시에서 찾으므로 다시 받지 않고, 받을 때는 무엇을 받았는지 stderr 에 한 줄 보여 줍니다. 나눔고딕은 넣기를 허용하는 정적 TrueType 폰트이고 SIL Open Font License 1.1(같은 폴더의 `OFL.txt`)을 따릅니다. 이 라이선스는 폰트를 넣는 것과 소프트웨어와 함께 재배포하는 것을 허용합니다. "Nanum", "NanumGothic" 은 예약 폰트 이름(Reserved Font Name)인데, 넣는 부분 집합은 이름을 `NAME` 으로 바꾸므로 이 이름을 쓰지 않습니다. `WHY_HWP_OFFLINE=1` 이면 내려받지 않고 오류에 그 사실을 적습니다. 받기에 실패하면 그 이유를 오류에 덧붙입니다. 다른 폰트를 쓰려면 Noto Sans KR 정적 TrueType 폰트를 설치하거나 `-regular`(굵은 글자가 있으면 `-bold` 도)를 줍니다.

### svgcheck

```sh
why-hwp svgcheck [-regular font.ttf] [-bold font.ttf] [-format plain|json] [-tol 2] <in.svg>
```

SVG 그림의 배치를 계산으로 검사합니다. 글자 폭은 `svgfont` 와 같은 방법으로 찾은 폰트의 advance 폭으로 재고, `font-size`, `text-anchor`, `tspan` 줄을 반영합니다. 위반은 넷입니다. 글자가 자기 상자(글자의 `x`, `y` 를 담은 가장 작은 `<rect>`, 테두리 선 두께만큼 안쪽이 좁아짐) 안쪽을 넘침, 서로 다른 `<text>` 의 글자끼리 겹침, 화살표 끝이 어느 상자 테두리에서도 `-tol` px 넘게 떨어짐(화살표는 `marker-start` 나 `marker-end` 가 있는 `line`, `polyline`, `path` 이고 양쪽 끝을 다 봄), 화살표가 자기 끝이 없는 상자 안을 지나감입니다. 화살표 끝 셋 이상이 3 x `-tol` px 안에 몰리면 화살촉이 별처럼 보이므로 경고입니다. 곡선·호가 있는 path 는 검사하지 않고, transform 은 `translate` 만 따라갑니다. 건너뛴 것은 notes 에 나옵니다. 위치는 요소 id, 없으면 요소 이름과 문서 순서 번호(`text#3`, `line#7`)에 글자 앞부분을 붙여 보여 줍니다. 위반이 있으면 종료 코드 1, 없으면 0(경고는 허용), 사용법 오류나 파일을 못 읽거나 쓸 폰트가 없으면 2 입니다.

## 빌드

Go 1.26 이상과 GNU make 가 필요합니다. `go.mod` 가 Go 1.27.5 툴체인을 요구하므로, 그보다 낮은 `go` 명령은 이 툴체인을 스스로 내려받습니다. Windows 에서는 Git Bash 에서 make 를 실행합니다.

```sh
make            # 현재 OS 용으로 bin/ 에 빌드
make dist       # 6개 플랫폼을 dist/why-hwp-<os>-<arch>[.exe] 로 빌드
make checksums  # dist/ 를 빌드하고 dist/SHA256SUMS 생성
make test       # go test ./...
```

`why-hwp version` 이 출력하는 버전은 `git describe --tags --always --dirty` 에서 옵니다. `make VERSION=v1.0.0` 으로 바꿀 수 있습니다.

주석 달린 `v*` 태그를 push 하면 `.github/workflows/release.yml` 이 테스트하고 6개 플랫폼을 빌드한 뒤, 바이너리와 `SHA256SUMS` 를 붙이고 태그 메시지를 노트로 쓴 GitHub 릴리즈를 만듭니다.

## 라이선스

[Apache License 2.0](LICENSE)

내장 엔진(`internal/engine/engine.wasm.gz`)에는 rhwp(MIT), resvg(Apache-2.0 또는 MIT), tiny-skia(BSD-3-Clause), Independent JPEG Group 의 작업에서 온 코드(IJG License), Latin Modern Math 글꼴의 일부(GUST Font License)와 그 밖의 Rust crate 가 들어 있습니다. 라이선스 전문과 crate 목록은 [`wasm/LICENSES/`](wasm/LICENSES/) 에 있습니다. 실행 중에 내려받는 글꼴은 why-hwp 에 들어 있지 않으며 각자의 라이선스를 따릅니다 (Times New Roman 대신 쓰는 Tinos: SIL Open Font License 1.1).
