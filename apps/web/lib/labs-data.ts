// Lab Guide screen (handson-plan §13, screen 4) data. Every field here is a
// *summary* of the corresponding docs/labs/mN-*.md file — the .md stays the
// canonical source (each card also renders docPath so a learner drifting
// from this summary can always check the original). predictions is kept in
// 1:1 correspondence (count and gist) with each lab's actual 事前予測 items;
// m15 has no 事前予測 section (it is the final exam, not a predict-first
// exercise), so its predictions array is empty.
//
// checkpoint mirrors `git tag -l 'checkpoint/*'`: every lab m2..m15 has a
// matching tag, including m14 (tagged at the Phase A completion commit —
// Phase B is a real AWS deploy verified to require zero code changes, so
// there is nothing further to tag; see docs/labs/m14-aws.md §8). x1 (the
// async SQS trace exercise) has checkpoint: null, but for a different
// reason — it is an 追加演習, not a milestone, so no checkpoint/x1 tag was
// ever meant to exist (see the plan's Global Constraints). x2 (the AWS
// serverless SQS+Lambda version of the same exercise) has checkpoint: null
// for the identical 追加演習 reason.
// apps/web/app/labs/page.tsx tells a null checkpoint apart by id prefix
// ("x" = additional exercise → 追加演習（タグなし）); the non-"x" fallback
// text（「タグなし（フェーズAのみ）」）is now unreachable dead code kept
// only as a defensive default, since m14 was the only milestone entry that
// used it.

export type LabEntry = {
  id: string; // "m2" .. "m15", or an "x"-prefixed id (x1, x2, ...) for an additional (non-milestone) exercise
  title: string; // docs/labs の見出しと一致
  docPath: string; // "docs/labs/m2-rest-dashboard.md"
  goal: string; // 目的の要約1文
  steps: string[]; // 手順の要約 2〜4項目（正は docPath と明記）
  predictions: { id: string; prompt: string }[]; // 事前予測欄と対応
  expected: string[]; // 期待される観測結果の要約
  checkpoint: string | null; // "checkpoint/m2"、x1 は null
};

export const LABS: LabEntry[] = [
  {
    id: "m2",
    title: "M2 — RESTでユーザーダッシュボードを表示する",
    docPath: "docs/labs/m2-rest-dashboard.md",
    goal:
      "ユーザーダッシュボード1画面の表示でRESTクライアントが何回HTTPリクエストを送るかを実測し、M3で比較する基準値を作る。",
    steps: [
      "make up-core でスタックを起動し、migrate-up と seed を実行済みか確認する",
      "ダッシュボードをRESTモードで表示し、Networkタブでリクエストを記録する",
      "ユーザーを変えて再実行し、リクエスト数が変わるか確認する",
    ],
    predictions: [
      { id: "1", prompt: "ダッシュボード1回の表示で発生するHTTPリクエストは何回か" },
    ],
    expected: [
      "「ダッシュボードを表示」1回につき /rest/users/{id} → orders → products の3リクエストが発生する",
      "画面の「HTTPリクエスト数」も3になる（ユーザー一覧取得は計測対象外）",
      "レスポンスにX-Trace-IDヘッダーが表示される（M6で本物のTrace IDに置き換わる）",
      "usersのレスポンスには画面が使わないemailも含まれる（over-fetching）",
    ],
    checkpoint: "checkpoint/m2",
  },
  {
    id: "m3",
    title: "M3 — 同じダッシュボードをGraphQL一回で取得する",
    docPath: "docs/labs/m3-graphql-vs-rest.md",
    goal:
      "同じダッシュボードをGraphQLの名前付きoperation1回で取得し、リクエスト数・転送量・レスポンス形状の違いと、スキーマで公開したフィールドしか返らない仕組みを確認する。",
    steps: [
      "GRAPHQL_PLAYGROUND_ENABLED=true で起動し、REST/GraphQL両モードの計測結果を記録する",
      "NetworkタブでUserDashboard operationが1リクエストになっていることを確認する",
      "GraphQL PlaygroundでUserDashboardクエリを実行し、pointsやordersを削って再実行する",
      "userの選択セットにemailを追加して何が返るか確認する",
    ],
    predictions: [
      { id: "1", prompt: "GraphQLモードのHTTPリクエスト数は何回か（RESTは3回）" },
      { id: "2", prompt: "合計バイト数はRESTと比べて増える／減る／ほぼ同じか" },
      { id: "3", prompt: "クエリから points を削るとレスポンスの points は残るか消えるか" },
    ],
    expected: [
      "GraphQLは/graphqlへの1回だけ（RESTの3回に対して）",
      "合計バイト数はRESTより小さくなる（over-fetchingが起きない）",
      "選択しなかったフィールドはレスポンスにキーごと存在しない",
      "スキーマ外のemailはGRAPHQL_VALIDATION_FAILED、存在しないユーザーIDはHTTP200のままNOT_FOUNDになる",
    ],
    checkpoint: "checkpoint/m3",
  },
  {
    id: "m4",
    title: "M4 — N+1問題を再現する",
    docPath: "docs/labs/m4-n-plus-one.md",
    goal:
      "クライアント通信が1回でも、バックエンドのDBクエリは注文明細の数に比例して増えることを実測し、通信回数と処理効率が別問題であることを確認する。",
    steps: [
      "GraphQLモードでユーザーを変えながらDBクエリ数を記録する（Aliceの直近3件の注文には明細12件の注文が含まれる）",
      "RESTモードでも同じユーザーを表示しDBクエリ数を比較する",
      "DEMO_DB_DELAY_MS=100 を設定して再起動し、明細数と所要時間の関係を比較する",
    ],
    predictions: [
      { id: "1", prompt: "明細1件のユーザーのダッシュボードでDBクエリは何回か" },
      { id: "2", prompt: "明細12件のユーザー（Alice）では何回か" },
      { id: "3", prompt: "DEMO_DB_DELAY_MS=100 にするとAliceのダッシュボード所要時間は約何ms増えるか" },
    ],
    expected: [
      "DBクエリ数は明細数にほぼ比例して増える（目安: 既定のgrpcモードで 2 + 注文数 + 明細数、localモードで 2 + 注文数 + 2×明細数）",
      "HTTPリクエスト数はGraphQL=1のまま変わらない（通信回数と処理効率は別の軸）",
      "DEMO_DB_DELAY_MS=100でも所要時間の増分は明細数に比例せず約100msにとどまる（商品取得が並行に走るため。N+1のコストはDBへの負荷として残る）",
      "RESTは商品取得が一括1回なので、明細数が増えてもクエリ数の伸びが緩やか",
    ],
    checkpoint: "checkpoint/m4",
  },
  {
    id: "m5",
    title: "M5 — DataLoaderでN+1を改善する（穴埋め課題G1）",
    docPath: "docs/labs/m5-dataloader.md",
    goal:
      "M4で実測したN+1をリクエストスコープのDataLoaderで改善してDBクエリ数の変化を確認し、batch関数を自分の手で実装する（Learner Gap G1）。",
    steps: [
      "DATALOADER_ENABLED=false/true を切り替え、Aliceのダッシュボードでクエリ数を記録する",
      "DEMO_DB_DELAY_MS=100 も組み合わせて所要時間の差を確認する",
      "make lab-reset-g1 でbatch関数をスタブ化し、テストの失敗内容を読む",
      "batch.go の LAB(G1) を実装してテストをgreenにし、模範実装と比較する",
    ],
    predictions: [
      {
        id: "1",
        prompt: "Alice（明細12件の注文を含む）のダッシュボードのDBクエリ数は、DataLoader OFF / ON でそれぞれ何回か",
      },
    ],
    expected: [
      "DataLoader ONで商品取得のクエリは明細数に関係なく原則1回になる",
      "DEMO_DB_DELAY_MS=100でも所要時間はOFF/ONでほとんど変わらず、DataLoaderの効果はクエリ数の減少として現れる",
      "在庫（stock）の取得は明細数ぶん残る（grpcモードではgRPC呼び出し、localモードではDBクエリとして。改善はまとめ方を実装した範囲のみ効く）",
      "lab-reset-g1直後は4テストが失敗し、実装が仕様を満たすと全テストがgreenになる",
      "リクエストをまたいでキャッシュは共有されない",
    ],
    checkpoint: "checkpoint/m5",
  },
  {
    id: "m6",
    title: "M6 — OpenTelemetryとJaegerでトレースを読む（穴埋め課題G2）",
    docPath: "docs/labs/m6-tracing-jaeger.md",
    goal:
      "1回の操作が同じTrace IDを持つ複数spanとしてつながることをJaegerで確認し、order.create業務スパンの手動計装を自分の手で実装する（Learner Gap G2）。",
    steps: [
      "GraphQLモードでダッシュボードを表示し、Jaegerでトレースの木構造とspan属性を観察する",
      "DataLoaderのON/OFFでウォーターフォールを比較する",
      "注文作成やエラー注文でorder.create・inventory.reserveのspanと、Collector停止時の挙動を確認する",
      "make lab-reset-g2 でorder.createの計装をスタブ化し、LAB(G2)を実装してgreenにする",
    ],
    predictions: [
      { id: "1", prompt: "GraphQLモードでダッシュボードを1回表示するとspanは何個くらい生成されるか" },
      { id: "2", prompt: "そのspanの親子関係はどんな木構造になるか" },
      { id: "3", prompt: "DataLoaderのON/OFFでJaegerのウォーターフォールはどう変わるか" },
    ],
    expected: [
      "1リクエストの全spanが同じTrace IDを持ち、各spanは異なるSpan IDを持つ",
      "GraphQLダッシュボードはdashboard.viewの下にrepository.*が並ぶ木構造になる",
      "DataLoader OFFで明細の数だけ横に重なって並ぶ商品取得spanが、ONではrepository.products.batch_get 1本に置き換わる",
      "Collectorを止めてもAPIはエラーにならず動き続ける（テレメトリーは業務を止めない）",
    ],
    checkpoint: "checkpoint/m6",
  },
  {
    id: "m7",
    title: "M7 — GraphQL固有の観測: /graphqlだけでは何も分からない",
    docPath: "docs/labs/m7-graphql-observability.md",
    goal:
      "GraphQLはURLが1つしかないためHTTPレベルの監視ではワークロードを区別できないこと、HTTP 200でも失敗しているリクエストがあることを、operation単位のspanとエラー記録で観測できるようにする。",
    steps: [
      "GraphQLモードでダッシュボードを表示し、GraphQL query spanの属性とresolver spanを確認する",
      "存在しないユーザーIDでクエリを実行し、HTTPステータスとJaegerでのspanを記録する",
      "Jaegerで graphql.operation.name と error=true を組み合わせて絞り込む",
      "GRAPHQL_COMPLEXITY_LIMIT や GRAPHQL_TRACE_DOCUMENT を切り替えて挙動を確認する",
    ],
    predictions: [
      {
        id: "1",
        prompt: "存在しないユーザーIDでUserDashboardを実行したとき、HTTPステータスは何で、Jaegerのトレースはエラーになるか",
      },
      { id: "2", prompt: "Jaegerで操作別に集計したいとき、span名とoperation nameのどちらを使うべきか" },
    ],
    expected: [
      "手順3はHTTP 200だが errors[].extensions.code=NOT_FOUND があり、Jaegerではspanがエラー（赤）になる",
      "span名は常にGraphQL query／mutationの2種類で、operation nameは属性にだけ入っている",
      "graphql.operation.name + error=true で「200なのに失敗した操作」だけを検索できる",
      "complexity制限を超えたクエリは実行前に拒否され、COMPLEXITY_LIMIT_EXCEEDEDが返る",
    ],
    checkpoint: "checkpoint/m7",
  },
  {
    id: "m8",
    title: "M8 — InventoryをgRPCサービスへ抽出する",
    docPath: "docs/labs/m8-grpc-inventory.md",
    goal:
      "在庫のローカル実装をgRPCサービスへ差し替え、呼び出し側のコードが変わらないこと、Trace IDがサービスをまたいで伝播すること、deadlineの働きを観測する。",
    steps: [
      "INVENTORY_MODE=local / grpc を切り替えて注文作成のトレースを比較する",
      "ReserveStockのclient span（api）とserver span（inventory）が2つ現れ、Trace IDが同一であることを確認する",
      "GraphQLスキーマとWebのコードが変わっていないことをgit diffで確認する",
      "INVENTORY_GRPC_TIMEOUT_MS=1 やinventoryサービス停止で挙動を確認する",
    ],
    predictions: [
      { id: "1", prompt: "INVENTORY_MODE=local と grpc で、注文作成1回のトレースのspan数はどう変わるか" },
      { id: "2", prompt: "gRPC呼び出しにはclient側・server側それぞれ何個spanが増えるか" },
      { id: "3", prompt: "deadlineを1msにすると、注文作成はどんなエラーになるか" },
    ],
    expected: [
      "grpcモードではReserveStockのclient span（api）とserver span（inventory）が現れ、Trace IDは全サービスで同一",
      "localモードでは同じ処理が1サービス内のspanになり、スキーマもWebも差分ゼロ",
      "deadline 1msでは即座にDEADLINE_EXCEEDED相当のエラーになりハングしない",
      "inventoryサービス停止中は在庫を触る操作だけが失敗する",
    ],
    checkpoint: "checkpoint/m8",
  },
  {
    id: "m9",
    title: "M9 — 障害注入とAPM的調査: コードを読む前に観測画面で絞り込む",
    docPath: "docs/labs/m9-fault-injection.md",
    goal:
      "意図的に注入した障害を、コードを読まずに観測画面（Jaegerのトレース検索・比較）だけで切り分ける訓練をする。",
    steps: [
      "ダッシュボードの障害シナリオセレクタで各シナリオを実行し、所要時間・DBクエリ数・エラーを記録する",
      "Jaegerで app.scenario=<シナリオ名> を条件に正常時のトレースと並べて比較する",
      "4つの調査課題（p95悪化・200なのに失敗・DBかgRPCか・N+1と遅いSQLの見分け）をRCAテンプレートに記録する",
    ],
    predictions: [
      { id: "1", prompt: "n_plus_one はトレース上でどう見えるか" },
      { id: "2", prompt: "db_slow はトレース上でどう見えるか" },
      { id: "3", prompt: "inventory_slow はトレース上でどう見えるか" },
      { id: "4", prompt: "inventory_error はトレース上でどう見えるか" },
      { id: "5", prompt: "graphql_partial_error はトレース上でどう見えるか" },
      { id: "6", prompt: "broken_propagation はトレース上でどう見えるか" },
    ],
    expected: [
      "db_slowはDB系spanが伸び、inventory_slowはgRPC spanがdeadlineでDEADLINE_EXCEEDEDになる",
      "inventory_errorは即座にInternalで失敗し、graphql_partial_errorはHTTP200のままerrors[]にDEMO_FAILUREが並ぶ",
      "n_plus_oneは小さなspanの群れ、db_slowは長いspanという対照的な形になる",
      "broken_propagationだけはトレースそのものが千切れ、inventory以下が別のTrace IDの断片になる",
    ],
    checkpoint: "checkpoint/m9",
  },
  {
    id: "m10",
    title: "M10 — ログ・メトリクスとトレースの相関: APMの三本柱",
    docPath: "docs/labs/m10-logs-metrics.md",
    goal:
      "トレースだけでなく構造化ログ（trace_id付き）とメトリクス（集計値）を使い、メトリクスで異常に気づき→トレースで構造を見て→ログで詳細を読むという調査の往復を体験する。",
    steps: [
      "ダッシュボード表示と注文作成を数回行い、Trace IDでAPIログをgrep検索する",
      "Collectorが再公開するPrometheusエンドポイント（:8889/metrics）を確認する",
      "inventory_errorシナリオでcommerce_orders_failed_totalの増加からJaegerのトレースへ掘り下げる",
      "reasonラベルの値の種類を数え、ユーザーIDのような値がラベルに無いことを確認する",
    ],
    predictions: [
      { id: "1", prompt: "JaegerでコピーしたTrace IDでAPIのログを検索すると、何行くらいヒットするか" },
      { id: "2", prompt: "commerce.orders.failed が増えるのはどんな操作をしたときか" },
    ],
    expected: [
      "ログはJSON1行1レコードで、同一リクエストのログすべてに同じtrace_idが付く",
      "http_server_*／rpc_*／graphql_operation_count_total／commerce_orders_*などが公開される",
      "reasonラベルは5種類までしか増えない（無限に増える値はラベルに存在しない）",
      "メトリクスで見つけた異常から、同じ時間帯・同じ操作名のトレースに到達できる",
    ],
    checkpoint: "checkpoint/m10",
  },
  {
    id: "m11",
    title: "M11 — 送信先をTempo/Grafanaへ切り替える: ベンダーロックインの範囲を知る",
    docPath: "docs/labs/m11-tempo-grafana.md",
    goal:
      "アプリの業務コードを1行も変えずにCollectorの設定だけでトレースの送信先を変更できることを実測し、OpenTelemetryが標準化する範囲とバックエンド固有の範囲を区別する。",
    steps: [
      "make up-plus で起動し、Tempo・Loki・Prometheus・Grafanaを追加する",
      "同じTrace IDをJaegerとGrafana→Explore→Tempoの両方で開いて比較する",
      "Grafana→Explore→PromQLでメトリクスを実行する",
      "make up-core に戻し、アプリコードの差分がゼロであることを確認する",
    ],
    predictions: [
      {
        id: "1",
        prompt: "JaegerとTempoの両方へ送るために変更が必要なファイルは、アプリコード／SDK設定／Collector設定のどれか",
      },
      { id: "2", prompt: "移行しても引き継げないもの（作り直しになるもの）を3つ挙げる" },
    ],
    expected: [
      "アプリ（services/・apps/）の差分はゼロ。変更されたのはCollector設定・Compose・Makefileだけ",
      "同じTrace IDのトレースが、JaegerとTempoの両方に同じspan数で存在する",
      "Grafana ExploreではTraceQL／PromQLというバックエンド固有の言語を使う（Jaegerの検索UIとは別物）",
    ],
    checkpoint: "checkpoint/m11",
  },
  {
    id: "m12",
    title: "M12 — AIアシスタント（Fake Provider）: LLMワークフローのトレース構造を先に学ぶ",
    docPath: "docs/labs/m12-assistant-fake.md",
    goal:
      "APIキー・課金・外部障害なしで、LLMアプリケーションの典型構造（入力検証→LLM判断→ツール呼び出し→LLM回答生成）をトレースの形として先に理解する。",
    steps: [
      "assistantサービス（:8082）を起動し、注文IDを1つ取得する",
      "/assistant/ask に質問を送り、trace_idをJaegerで開いてspan構造を事前予測と比べる",
      "注文IDなし・存在しない注文IDでもtool_callsと回答の違いを見る",
      "npm testがAPIキーなしで通ること、ログに質問・回答全文が出ていないことを確認する",
    ],
    predictions: [
      {
        id: "1",
        prompt: "「注文の状態は？」と聞いたとき support.answer の下に並ぶspanは何個で、どんな順番か",
      },
      { id: "2", prompt: "ツール呼び出しのspanの下には、どのサービスのspanが続くか" },
    ],
    expected: [
      "support.answer → input.validate → llm.generate → tool.get_order_status → commerce-apiのGraphQL → 2回目のllm.generateという構造になり、assistantとapiが同じTrace IDでつながる",
      "注文IDなしの質問はtool_calls:0で聞き返し、存在しないIDはnot_foundを返して状態を捏造しない",
      "spanにもログにも、質問・回答の全文は記録されない",
    ],
    checkpoint: "checkpoint/m12",
  },
  {
    id: "m13",
    title: "M13 — OpenAIとLangfuse: 汎用トレースとLLM固有観測の違い（穴埋め課題G3）",
    docPath: "docs/labs/m13-openai-langfuse.md",
    goal:
      "同じsupport.answerリクエストをJaeger（システム全体）とLangfuse（LLM固有: model・トークン・コスト・品質スコア）の両方から観測し、両者の役割の違いを理解する。あわせてマスキング関数を自分で実装する（Learner Gap G3）。",
    steps: [
      "前半（キー不要）: npm testがスタブサーバー相手に全通ることとscores.tsの自動評価4種を確認する",
      "make lab-reset-g3 でmasking.tsをスタブ化し、LAB(G3)を実装してgreenにする",
      "後半（OpenAI/Langfuseキーが必要）: 質問してJaegerとLangfuseの両方で同じTrace IDのトレースを開く",
      "TRACE_CONTENT=true にしてマスク済み本文がLangfuseに現れることを確認する",
    ],
    predictions: [
      { id: "1", prompt: "TRACE_CONTENT=false のとき、Langfuseに送られる情報・送られない情報は何か" },
      { id: "2", prompt: "status_grounded スコアが0になるのはどんな回答のときか" },
    ],
    expected: [
      "Jaegerはsupport.answerの構造と時間を見せるが、トークン・コスト・prompt versionは持たない",
      "Langfuseはmodel・usage・レイテンシ・prompt_versionとスコアを見せるが、GraphQL以下のDB内訳は見えない",
      "TRACE_CONTENT=falseでは本文が一切Langfuseへ行かず、trueではマスク済み本文だけが行く",
      "APIキーなしでも npm test は26件すべて通る",
    ],
    checkpoint: "checkpoint/m13",
  },
  {
    id: "m14",
    title: "M14 — AWS拡張: ローカル計装をX-Ray / CloudWatchへ接続する",
    docPath: "docs/labs/m14-aws.md",
    goal:
      "ローカルのCollector→Jaeger/Tempoで見ていたトレースを、アプリの業務コードをほぼ変えずにAWSのマネージド可観測性（X-Ray/CloudWatch）へ送り替える。",
    steps: [
      "フェーズA: make docker-build でコンテナ化し、make tf-init / tf-validate をDocker内で実行する",
      "infra/aws/ の ecs.tf・adot-config.yaml・iam.tf を読み、ADOTサイドカー構成を追う",
      "（フェーズB・要AWS認証情報）terraform applyでデプロイし、X-Ray/CloudWatchでサービス間トレースを確認する",
      "確認後は make tf-destroy で削除する",
    ],
    predictions: [
      { id: "1", prompt: "JaegerからX-Rayへ送信先を変えるために、アプリのGoコードに必要な変更は何行か" },
      { id: "2", prompt: "アプリコンテナ自身に必要なAWS権限（IAM）は何か" },
    ],
    expected: [
      "アプリのGoコードの変更は実質ゼロ。送信先の切替はADOT設定で完結する",
      "アプリコンテナにはAWS権限が付いていない（書けるのはADOTサイドカーのタスクロールだけ）",
      "X-RayのサービスマップにAPI→inventory（gRPC）やassistant→API（GraphQL）が線でつながって見える",
      "CloudWatch Logsでも同じtrace_idでログを検索できる",
    ],
    checkpoint: "checkpoint/m14",
  },
  {
    id: "m15",
    title: "M15 — 最終課題: 「AIサポートが遅く、ときどき誤った案内を返す」",
    docPath: "docs/labs/m15-final-assignment.md",
    goal:
      "これまでの全ての道具（トレース・ログ・メトリクス・DBクエリ数・Langfuseスコア）を使い、原因を知らされていない障害を観測データだけから特定してRCAとして報告する（本リポジトリの卒業試験）。",
    steps: [
      "./scripts/final-exam.sh で障害を仕込み、make down && make up-core で反映する（コード・.env・スクリプトは見ない）",
      "正常系の基準値を思い出しつつ、ダッシュボード表示・注文作成・アシスタント問い合わせを数回行う",
      "Jaeger・メトリクス・ログ・DBクエリ数を突き合わせて仮説→検証を繰り返す",
      "原因を特定したら docs/rca-template.md を埋め、final-exam.sh reveal で答え合わせする",
    ],
    predictions: [],
    expected: [
      "3つの障害はそれぞれ違う道具（トレースの形／品質スコア／DBクエリ数等）で最も早く見つかる",
      "「遅い」系の障害はトレースのウォーターフォールの形（同じspanの群れか、1本の長いspanか、途中で切れているか）が語る",
      "「誤答」系の障害はHTTPもトレースも正常に見え、回答内容と根拠（tool結果）の突き合わせでしか捕まらない",
      "DBクエリ数・DEADLINE_EXCEEDED・tool.ok=false は、それぞれ過去のラボ（M4/M8/M12）のsignatureそのもの",
    ],
    checkpoint: "checkpoint/m15",
  },
  {
    id: "x1",
    title: "x1 — SQSを使った非同期トレース（追加演習）",
    docPath: "docs/labs/x1-async-sqs.md",
    goal:
      "注文作成イベントがSQS互換キュー（ElasticMQ）を経由してworkerサービスに届いたとき、非同期境界でもトレースが繋がることを観察し、traceparentがメッセージ属性で運ばれる仕組みを理解する。",
    steps: [
      "make up-async でElasticMQとworkerを起動し、.env の ORDER_EVENTS_MODE=sqs を確認・設定する",
      "注文を作成して X-Trace-ID を控え、.run/worker.log の order event processed 行と trace_id を突き合わせる",
      "Jaegerで同一Trace ID内の order.event.publish（Producer）と order.event.process（Consumer）を確認する",
      "docker compose stop elasticmq の状態でも注文作成が成功し警告ログのみになることを確認する",
    ],
    predictions: [
      { id: "1", prompt: "注文作成のTrace IDと、workerのログに出るtrace_idは同じか違うか" },
      { id: "2", prompt: "Jaegerのトレースにworkerのspanは現れるか" },
    ],
    expected: [
      "注文作成レスポンスのTrace IDとworkerログのtrace_idは完全に一致する",
      "Jaegerの同一トレースに order.event.publish（commerce-api, Producer）と order.event.process（commerce-worker, Consumer）が並ぶ",
      "scripts/demo/05-async-trace.sh はキューの深さが数秒以内に0へ戻ることを確認できる",
      "ElasticMQ停止中でも注文作成はHTTP 201のまま成功し、APIログに警告が1行出るだけ（グレースフルデグラデーション）",
    ],
    checkpoint: null,
  },
  {
    id: "x2",
    title: "x2 — SQS + Lambda consumerによるサーバーレス非同期トレース（追加演習）",
    docPath: "docs/labs/x2-aws-serverless.md",
    goal:
      "注文作成イベントをSQS+Lambda（event source mapping）で処理したとき、x1で確認した非同期トレース伝播の原理がサーバーレス構成でも成立することを確認し、ECSとLambdaのIAMロール分割の違いを観察する。M14フェーズB前提。",
    steps: [
      "make lambda-build でcmd/lambdaをビルドし、ADOT Lambda拡張（Collector）レイヤーのARNを公式ドキュメントから取得する",
      "terraform.tfvars に enable_serverless=true と adot_lambda_layer_arn を設定し、make tf-plan で差分（SQS/Lambda/ESM/IAM新規分+api task definitionの更新のみ）を確認する",
      "make tf-apply → ALB経由で注文作成 → X-Rayで order.event.publish→order.event.process の同一トレース連結を確認する",
      "CloudWatch Logsでtrace_id相関を確認し、enable_serverless=false に戻すかtf-destroyで後片付けする",
    ],
    predictions: [
      {
        id: "1",
        prompt:
          "注文作成レスポンスのTrace IDと、Lambda関数のCloudWatch Logsに出るorder event processedログのtrace_idは、x1のworkerの場合と同じく一致するか",
      },
      {
        id: "2",
        prompt:
          "Lambda consumer（services/worker/cmd/lambda）のコードには、x1のworkerのようなSQSの受信ループ（ReceiveMessageの呼び出し）があるか、無いか",
      },
      {
        id: "3",
        prompt:
          "X-Rayへの書き込み権限を持つIAMロールの分かれ方は、ECS（M14: 実行ロールとタスクロールの2つ）とLambda（本演習）とで同じか違うか",
      },
    ],
    expected: [
      "注文作成レスポンスのX-Trace-IDとCloudWatch Logsのtrace_idは完全に一致する",
      "lambdahandler.HandleにReceiveMessage/DeleteMessageの呼び出しは無い（event source mappingが受信ループを肩代わりする）",
      "ECSは実行ロール/タスクロールでX-Ray権限を分離するが、Lambdaは単一の実行ロールにSQS消費権限とX-Ray権限が同居する",
      "make tf-planの差分はSQS/Lambda/ESM/IAM新規分とapi task definitionの更新（+api serviceのin-place更新）だけで、ALB/RDS/他サービスには影響しない",
    ],
    checkpoint: null,
  },
];
