# 用語集

このページは、`docs/text/00`〜`09`の各章で初出定義された用語を1つの索引にまとめたものである。並び順は五十音順ではなく、章の登場順→章内での出現順とした。本テキストは00→09の順に前の章の用語をそのまま前提として積み上がる構成になっており（[README](./README.md)参照）、読んできた順のまま引ける索引の方が、「あの用語は確か中盤の章で出てきた」という記憶を手がかりに探しやすいためである。なお序章（第00章）は概観の章として一部の用語に一言だけ触れ、詳しい説明は対応章に譲ると自ら宣言しているため、初出列は単なる語の初登場ではなく「定義を主に担う章」を指す。各行の定義は対応する章の初出定義と同じ意味であり、初出列のリンクから元の文脈を確認できる。

| 用語 | 一言定義 | 初出 |
| --- | --- | --- |
| 可観測性（observability） | システムの内部で何が起きているかを、ログ・メトリクス・トレースなど外部から得られる出力だけを手がかりに説明できる性質。 | [第00章](./00-introduction.md) |
| under-fetching | 1回のリクエストで画面に必要なデータが揃わず、追加のリクエストが要る性質。 | [第01章](./01-rest-and-graphql.md) |
| over-fetching | レスポンスの形がサーバー側で固定され、呼び出し側がフィールドを選べないために、使わないフィールドまで転送されること。 | [第01章](./01-rest-and-graphql.md) |
| named operation | クエリ・ミューテーションに付ける名前。 | [第01章](./01-rest-and-graphql.md) |
| リゾルバー（resolver） | クエリのフィールドごとにデータ取得を担当する関数。 | [第01章](./01-rest-and-graphql.md) |
| introspection | スキーマ構造を問い合わせられる仕組み。 | [第01章](./01-rest-and-graphql.md) |
| N+1問題 | 一覧取得1回＋関連データ取得N回で計1+N回のクエリが発生する現象。 | [第02章](./02-n-plus-one.md) |
| 接続プール（connection pool） | アプリがDBへの接続を使い回すための仕組み。同時に使える接続の数に上限がある。 | [第02章](./02-n-plus-one.md) |
| DataLoader | 同一リクエスト内の複数の取得要求をまとめて一括処理する仕組み。 | [第02章](./02-n-plus-one.md) |
| バッチング（batching） | keyを1件ずつ取得したいという要求を短い時間だけ貯めてから、1回の一括取得にまとめること。 | [第02章](./02-n-plus-one.md) |
| リクエストスコープ | 1つのHTTPリクエストの処理中だけ生きる範囲。 | [第02章](./02-n-plus-one.md) |
| トレース（trace） | 1回のリクエストが内部でどんな順序・階層で処理されたかを木構造として記録したもの。 | [第03章](./03-tracing-basics.md) |
| span | 処理の1区間を表す記録単位。名前・開始時刻・終了時刻・属性・親子関係を持つ。 | [第03章](./03-tracing-basics.md) |
| Trace ID | 1つのリクエストに属するすべてのspanが共有する、リクエスト全体を貫く識別子。 | [第03章](./03-tracing-basics.md) |
| Span ID | 個々のspanを一意に指す識別子。 | [第03章](./03-tracing-basics.md) |
| 伝播（propagation） | spanの情報（context）を、関数呼び出しやプロセスをまたいで引き継いでいく規約。 | [第03章](./03-tracing-basics.md) |
| traceparent | Trace ID・Span IDを載せてHTTP/gRPCの通信に乗せる、W3C標準のヘッダー。 | [第03章](./03-tracing-basics.md) |
| カーディナリティ（cardinality） | ある項目が取りうる値の種類の多さ。値の種類が非常に多い状態を高カーディナリティと呼ぶ。 | [第03章](./03-tracing-basics.md) |
| OTel（OpenTelemetry） | span生成やcontext伝播を共通のAPI/SDKで扱うための業界標準仕様。 | [第03章](./03-tracing-basics.md) |
| サンプリング（sampling） | 記録するトレースを全量にするか（AlwaysOn＝全span記録）、割合ベースで間引くか（ParentBased＋Ratio）を決める仕組み。 | [第03章](./03-tracing-basics.md) |
| Collector | Jaegerなどのバックエンドへ送る前にテレメトリーを受け取る中継役。 | [第03章](./03-tracing-basics.md) |
| operation | クエリ・ミューテーション1回の実行。 | [第04章](./04-graphql-observability.md) |
| exceptionイベント（exception event） | spanに付随する、発生時刻付きの記録。 | [第04章](./04-graphql-observability.md) |
| resolver span | `Object.Field`の形（例: `resolver Query.user`）の名前を持つ、フィールドごとに張られるspan。 | [第04章](./04-graphql-observability.md) |
| PII（Personally Identifiable Information） | 氏名やメールアドレスのような、個人を特定できる情報。 | [第04章](./04-graphql-observability.md) |
| gRPC | HTTP/2上に構築されたRPC（Remote Procedure Call、遠隔手続き呼び出し）フレームワーク。 | [第05章](./05-grpc-boundaries.md) |
| Protocol Buffers | `.proto`ファイルにメッセージ型とRPCを宣言すると各言語のコードを生成できるIDL（Interface Definition Language、契約定義言語）。 | [第05章](./05-grpc-boundaries.md) |
| deadline | あらかじめ設定する「ここまでに応答がなければ諦める」という期限。 | [第05章](./05-grpc-boundaries.md) |
| metadata | gRPCにおけるHTTPヘッダー相当の付帯情報。 | [第05章](./05-grpc-boundaries.md) |
| 冪等性（idempotency） | 同じ操作を複数回実行しても結果が変わらない性質。 | [第05章](./05-grpc-boundaries.md) |
| gRPC status | RPCの成否と種別を表す標準化されたコードとメッセージ。 | [第05章](./05-grpc-boundaries.md) |
| 分散トランザクション | 複数サービスに跨る更新の原子性の問題。 | [第05章](./05-grpc-boundaries.md) |
| 補償（compensation） | 処理の失敗時に、それ以前の更新を逆操作で打ち消すこと。 | [第05章](./05-grpc-boundaries.md) |
| Sagaパターン | ローカルな更新＋失敗時の補償の連鎖で整合性へ近づけるパターン。 | [第05章](./05-grpc-boundaries.md) |
| APM（Application Performance Monitoring） | メトリクス・トレース・ログという3種類の信号を組み合わせて、アプリケーションの性能と異常を継続的に調査する実践。特定の1製品を指す言葉ではない。 | [第06章](./06-apm-investigation.md) |
| メトリクス（metrics） | 数値を時系列で集計した信号。 | [第06章](./06-apm-investigation.md) |
| 構造化ログ | 自由なテキストではなく、機械的に解析できるキーと値の組として1行1レコードを出力するログ。 | [第06章](./06-apm-investigation.md) |
| ラベル（label） | メトリクスの値に付随するキーと値の組。組合せごとに独立した時系列が1本作られる。 | [第06章](./06-apm-investigation.md) |
| 障害注入 | `X-Demo-Scenario`ヘッダーに値を指定すると、対応する障害を注入できる仕組み。 | [第06章](./06-apm-investigation.md) |
| DoS（Denial of Service） | サービス妨害。サービスを使えない状態や、極端に遅い状態に追い込むこと。 | [第06章](./06-apm-investigation.md) |
| ベンダーロックイン | 特定の製品に依存しすぎて他社製品へ乗り換えるコストが高くなる状態。 | [第07章](./07-portability.md) |
| テレメトリー | トレース・メトリクス・ログの総称。 | [第07章](./07-portability.md) |
| OTLP | OpenTelemetry Protocol。テレメトリーをネットワーク越しに送るための共通のデータ形式。 | [第07章](./07-portability.md) |
| TraceQL | Tempo固有のトレース検索クエリ言語。 | [第07章](./07-portability.md) |
| PromQL | Prometheus固有の時系列クエリ言語。 | [第07章](./07-portability.md) |
| ADOT | AWS Distro for OpenTelemetry。AWSが配布するOTel Collectorの派生ディストリビューション。 | [第07章](./07-portability.md) |
| tool calling | LLMが外部関数の呼び出しを要求し、結果を受け取ってから回答を続ける仕組み。 | [第08章](./08-llm-observability.md) |
| masking | 本文中の機微情報を伏字へ置き換える処理。 | [第08章](./08-llm-observability.md) |
| Langfuse | LLM専用の観測基盤。 | [第08章](./08-llm-observability.md) |
| prompt | LLMへの指示文。 | [第08章](./08-llm-observability.md) |
| correct-looking but wrong | 回答は返っているのに中身が間違っている、見た目は正しそうだが中身が誤っている障害。 | [第08章](./08-llm-observability.md) |
| RCA（Root Cause Analysis） | 根本原因分析。障害の直接の引き金だけでなく、それが起こり得た構造的な理由まで掘り下げて記録する手法。 | [第09章](./09-final-exam-guide.md) |
| 直接原因 | 何が壊れたかという、障害の直接の引き金。 | [第09章](./09-final-exam-guide.md) |
| 根本原因 | なぜそれが起き得たかという、構造的な理由。 | [第09章](./09-final-exam-guide.md) |
