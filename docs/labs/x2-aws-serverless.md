# x2 — SQS + Lambda consumerによるサーバーレス非同期トレース（追加演習）

> 関連テキスト: [第07章 可搬性とロックイン](../text/07-portability.md)

> これはマイルストーンではない**追加演習**である（`checkpoint/x2`のようなタグは存在しない）。x1（ElasticMQ + 常駐workerプロセスによるポーリング型consumer）で確認した非同期トレース伝播の仕組みを、AWS本番構成の代表例であるAmazon SQS + AWS Lambda + event source mappingで再確認する。**M14フェーズB（`docs/labs/m14-aws.md`）を実施済みで、ECS Fargate + ALB + RDSがすでにAWS上で稼働していること**を前提とする——`infra/aws/`のTerraformファイル一式（`variables.tf`・`iam.tf`・`ecs.tf`）を共有しているため、M14フェーズBの上に追加する形でしか成立しない。

> **費用と認証情報の確認必須**: 本演習が追加するSQSキュー1本・Lambda関数1つ・event source mapping 1本は単体では低コストだが、前提であるM14フェーズBのECS Fargate×3・ALB・RDSがすでに課金中であることに変わりはない。**演習後は必ず「7. 追加課題」の前に destroy 手順を実施すること**（本演習分だけを止めるか、M14フェーズB全体を含めて `make tf-destroy` するかは§3手順13を参照）。

## 1. 目的

注文作成イベントをSQSへ送り、AWS Lambda（event source mapping経由の起動）で処理したとき、x1でElasticMQ + 常駐workerのポーリングによって確認した非同期トレース伝播の原理が、サーバーレスの受信構成でも変わらず成立することを確認する。あわせて、ECSサイドカー構成（M14）とLambda拡張構成とで、テレメトリー送信に必要なIAMロールの分割のされ方がどう違うかを観察する。

## 2. 事前予測（記入欄）

実行する前に、結果を予測して記入する。

- 予測: 注文作成レスポンスのTrace IDと、Lambda関数のCloudWatch Logsに出る`order event processed`ログの`trace_id`は、x1のworkerの場合と同じく一致するか:
- 予測: Lambda consumer（`services/worker/cmd/lambda`）のコードには、x1のworker（`services/worker/cmd/worker`）のようなSQSの受信ループ（`ReceiveMessage`の呼び出し）があるか、無いか:
- 予測: X-Rayへの書き込み権限を持つIAMロールの分かれ方は、ECS（M14: 実行ロールとタスクロールの2つ）とLambda（本演習）とで同じか違うか:

## 3. 手順

1. M14フェーズBがすでに`tf-apply`済みであることを確認する（AWSコンソールでECSクラスタ`traceable-commerce`とALBが存在するかで確認できる）。`enable_serverless`の既定値は`false`なので、このステップまでは追加課金が発生していない。

2. Lambda consumerをビルドする:

   ```sh
   make lambda-build
   ```

   `services/worker/cmd/lambda`を`GOOS=linux GOARCH=arm64`でビルドし、`bootstrap`という実行ファイル名にしたうえで`infra/aws/dist/lambda-consumer.zip`へzip化する（`Makefile`の`lambda-build`ターゲット参照）。`unzip -l infra/aws/dist/lambda-consumer.zip`で`bootstrap`が入っていることを確認できる。

3. ADOT Lambda拡張（Collector）レイヤーのARNを取得する。公式ドキュメント [AWS Distro for OpenTelemetry Lambda Support For Go](https://aws-otel.github.io/docs/getting-started/lambda/lambda-go/) のARN表から、自分のリージョン・アーキテクチャの行を確認する。

   **なぜリージョン・アーキテクチャごとに違うARNになるのか**: Lambdaレイヤーはリージョンに閉じたリソースであり、公開されたリージョンでしか参照できない。加えてこのレイヤーはネイティブコードを含むため、CPUアーキテクチャ（`x86_64`向けの`amd64`表記 / `arm64`）ごとに別バイナリ・別ARNとして配布されている。本リポジトリの既定値（`region = "ap-northeast-1"`、Lambdaの`architectures = ["arm64"]`）に対応するARNは執筆時点で次の形だった（**バージョン番号は随時更新されるため、必ず上記表の現在値を確認すること**）:

   ```
   arn:aws:lambda:ap-northeast-1:901920570463:layer:aws-otel-collector-arm64-ver-0-117-0:1
   ```

   **アカウントID`901920570463`は自分のものに置き換えない**: このARNのうち変わり得るのはregion・architecture・version番号だけであり、`901920570463`はAWSがADOTレイヤーを公式に配布しているアカウントIDで固定である（2026-07-19のリハーサルで実際に受講者から出た疑問点）。自分のAWSアカウントIDに書き換える必要は無い。ARNが実在するかは、`tf-apply`前に次のコマンドで確認できる:

   ```sh
   aws lambda get-layer-version-by-arn --arn <上記ARN> --region ap-northeast-1
   ```

   `ResourceNotFoundException`が返る場合は、たいていバージョン番号（`:ver-0-117-0:1`の部分）が古い・廃止されたものを参照している。公式ドキュメントの表から該当リージョン・アーキテクチャの行を取り直し、最新のバージョン番号でARNを組み立て直す。

   **なぜ「Go向け」の自動計装レイヤーではなく「Collector」レイヤーを使うのか**: 上記ドキュメントは、Python/Node.js/Java/.NETには自動計装レイヤーがある一方、Goは自動計装を受け取れず手動でのSDKセットアップが必要である、と説明している。本演習の`services/worker/cmd/lambda`（F1で実装済み）はまさにこの「手動計装」を自分で行っている（`observability.Setup`でOTel SDKを初期化し、`internal/lambdahandler`が`order.event.process`スパンを自分で開始する）。したがって必要なのは自動計装SDKではなく、アプリが送るOTLPを受けてX-Rayへ転送するだけの**Collector拡張**であり、上記の`aws-otel-collector-<arch>-ver-*`レイヤーがそれにあたる（バージョン番号違いはあるが、`infra/aws/ecs.tf`のADOTサイドカーと同じ`aws-otel-collector`系列であることに変わりはない）。

   **exec wrapperは不要**: AWSの自動計装レイヤー（Python/Node.js/Java/.NET向け）には、その言語ランタイム自身の起動プロセスを差し替えるための環境変数（`AWS_LAMBDA_EXEC_WRAPPER`）が登場する。しかしGoの`provided.al2023`カスタムランタイムには差し替える対象の「言語ランタイムプロセス」がそもそも存在しない——`cmd/lambda`がビルドした`bootstrap`自体がランタイムそのものである（F1のコメント参照）。一方、Lambda拡張（Extensions API）はランタイムの種類（マネージド/カスタム）に関わらずLambdaサービス自身がINITフェーズで自動的に起動する仕組みであり、この点でexec wrapperとは無関係に動作する——Go向けの公式ドキュメントにも`AWS_LAMBDA_EXEC_WRAPPER`に相当する設定は登場しない。`infra/aws/serverless.tf`が`layers = [var.adot_lambda_layer_arn]`を指定するだけで済んでいるのはこのためである。

4. `infra/aws/terraform.tfvars`に追記する（M14フェーズBですでに作成済みのファイルに追記する）:

   ```hcl
   enable_serverless      = true
   adot_lambda_layer_arn  = "arn:aws:lambda:ap-northeast-1:901920570463:layer:aws-otel-collector-arm64-ver-0-117-0:1"  # 手順3で確認した現在値に置き換える
   ```

5. 差分を確認する:

   ```sh
   make tf-plan
   ```

   次のリソースが**新規作成**として現れることを確認する（`infra/aws/serverless.tf`・`iam.tf`参照）: `aws_sqs_queue.order_events`、`aws_cloudwatch_log_group.lambda_order_events`、`aws_lambda_function.order_events_consumer`、`aws_lambda_event_source_mapping.order_events`、`aws_iam_role.lambda_execution`とその`aws_iam_role_policy.lambda_execution`、api task roleに追加される`aws_iam_role_policy.order_events_publish`。

   加えて、既存の`aws_ecs_task_definition.api`が**置き換え**（`-/+`）として現れることを確認する——AWSのタスク定義はリビジョン単位で不変（あるリビジョンの中身を書き換えるAPIは無く、変更のたびに新しいリビジョンを登録し直すしかない）であるため、Terraformはこれを`~`のin-place更新ではなく、破棄→新規作成の`-/+`置き換えとして表す。一方`aws_ecs_service.api`は**in-placeで更新**（`~`）として現れる——サービス側は参照する`task_definition`のARNを新しいリビジョンに差し替えるだけで済み、サービス自体を作り直す必要が無いためである。`ecs.tf`のapiコンテナ環境変数が`local.order_events_env`（`ORDER_EVENTS_MODE=sqs`・`ORDER_EVENTS_QUEUE=order-created`）を追加で含むようになるため、api task definitionとそれを参照するapi serviceの2つだけがこの意味で変わる。inventory/assistantのタスク定義・サービス、ALB、RDSなど無関係なリソース（`aws_ecs_task_definition.inventory`・`aws_ecs_task_definition.assistant`・`aws_db_instance.postgres`・`aws_lb.lab`等）には変更が無いことを確認する。

6. インフラを作成する（課金開始）:

   ```sh
   make tf-apply
   ```

   `apply`完了後、`aws_ecs_service.api`は新しいタスク定義リビジョンへローリング更新される。この更新を引き起こすのは「ECSがリビジョンの変更を自分で検知して自発的にデプロイを開始する」からではない——ECSはタスク定義のリビジョンをポーリングして自律的に反応する仕組みを持たない。実際に起きているのは手順5で見た`aws_ecs_service.api`のin-place更新（`~`）そのものであり、Terraformの`apply`がこのサービスに対して`task_definition`を新しいリビジョンARNへ変更する`UpdateService`呼び出しを明示的に発行し、その`UpdateService`呼び出しをECSが受け取って初めてローリングデプロイが始まる。したがって`aws ecs update-service --force-new-deployment`（タスク定義を変えずに強制再デプロイしたいときのフラグ）を別途叩く必要は無い——`task_definition`の変更それ自体がデプロイのトリガーとして十分である。**x1と違い、ここではローカルの`.env`を書き換える必要はない**——`ORDER_EVENTS_MODE`はTerraformの`ecs.tf`（`local.order_events_env`）がAWS上のコンテナ環境変数として直接注入するため、ローカルの`.env`は無関係である。ローカルの`.env`がAWS上で走るコンテナの環境には反映されない、という同じ構図は、M14フェーズB §5がDATABASE_URLについて（SSMパラメータの値をローカル`.env`へ手動で書き写す必要があった＝ローカル`.env`はそもそもAWS側の設定源ではない）示したのと同じである。

7. 実在のユーザーID・商品IDを控える（`m14-aws.md`§4手順6と同じ、ALB経由のcurl）。

8. 注文を作成し、レスポンスの`X-Trace-ID`を控える（`ALB`は`m14-aws.md`§4手順6と同じ、`terraform output alb_dns_name`の値）:

   ```sh
   ALB=<alb_dns_nameの出力値>
   curl -si -X POST "http://$ALB/rest/orders" \
     -H 'Content-Type: application/json' \
     -d '{"user_id":"<控えたユーザーID>","items":[{"product_id":"<控えた商品ID>","quantity":1}]}'
   ```

9. X-Rayで手順8のTrace IDを開く。**コンソールの探し方**（単独のX-Rayコンソールが無くCloudWatchへ統合されている点）と**Trace ID表記の変換が必要**な点（W3C形式32桁 → `1-{先頭8桁}-{残り24桁}`）は、いずれも`m14-aws.md`§4手順7の注記と同じである。`order.event.publish`（`commerce-api`、SpanKind=Producer）スパンが見えることを確認する。

10. 同一トレース内に`order.event.process`（`commerce-worker`、SpanKind=Consumer）スパンが**Lambda関数側から**現れることを確認する。x1でJaegerに見えたのと同じ2スパン構成が、送信先だけX-Rayに変わって成立している。

11. CloudWatch Logs（ロググループ`/aws/lambda/traceable-commerce-order-events-consumer`）で、`order event processed`ログ行の`trace_id`が手順8のTrace ID（W3C形式のまま、変換不要——`m14-aws.md`§4手順7と同じ理由）と一致することを確認する。

12. （任意）Lambda関数`traceable-commerce-order-events-consumer`のコンソール「モニタリング」タブ（またはCloudWatchメトリクスの`AWS/Lambda`名前空間、`Invocations`）で呼び出し回数を確認し、event source mappingの`batch_size = 5`（`serverless.tf`）との関係を考える——1回の注文＝1メッセージなので、続けて複数回注文しない限りバッチは1件のままである。

13. 確認が済んだら後片付けする。2通りの選択肢がある:
    - x2部分だけ止め、M14フェーズBは引き続き使うなら: `terraform.tfvars`の`enable_serverless`を`false`に戻し、`make tf-plan`で削除方向の差分（手順5と逆）だけになることを確認してから`make tf-apply`する。
    - M14フェーズB自体ももう使わないなら: `make tf-destroy`でまとめて削除する（ECS/ALB/RDSも含め全てが対象になる。`docs/labs/m14-aws.md`§4手順8と同じ）。

    **いずれかを必ず実行すること。** 課金を止め忘れた場合の影響は本ドキュメント冒頭の費用警告を参照。

## 4. 実測結果（記入欄）

- 注文作成時のTrace ID:
- CloudWatch Logsで確認した`trace_id`（手順11）:
- X-Rayで確認したスパンの並び（`order.event.publish`→`order.event.process`）:
- `make tf-plan`（手順5）で実際に表示された差分の一覧:

## 5. 期待される観測結果

- 手順8の`X-Trace-ID`と手順11のCloudWatch Logsの`trace_id`は完全に一致する。x1でElasticMQ + workerプロセスにより確認したのと同じ「非同期境界を越えてもTrace IDは継続する」という結論が、SQS + Lambdaのサーバーレス構成でも成立する（実測例・2026-07-19: `POST /rest/orders`は201、単一トレースの総時間55msで確認できた。内訳は`repository.user.get`4ms・`order.create`50ms・`repository.products.batch_get`3ms・`inventory.v1.InventoryService/ReserveStock`12ms（リモート側`commerce-inventory`の`inventory.reserve`11ms）・`repository.order.create`9ms・`order.event.publish`26ms・`order.event.process`0ms(*) で、これらすべてが1本のトレースに収まっていた）。
- `services/worker/internal/lambdahandler/handler.go`のコードには`ReceiveMessage`や`DeleteMessage`の呼び出しが一切無い——`events.SQSEvent`を受け取って処理するだけである。x1の`services/worker/internal/consumer`（自前の`ReceiveMessage`ループを持つ）と対照的に、受信ループ自体がevent source mappingというAWS側の機能に置き換わって消えている。
- ECS（M14）ではX-Ray書き込み権限を持つのは**タスクロール**（ADOTサイドカー専用）だけで、実行ロール（ECS自身がイメージ取得・ログ書き込みに使う）は別に存在する。Lambdaにはその区別が無く、**単一の実行ロール**（`aws_iam_role.lambda_execution`）にSQS消費権限とX-Ray書き込み権限が同居する（`infra/aws/iam.tf`の該当コメント参照）。
- `make tf-plan`（手順5）の差分は、新規4リソース（SQSキュー・CloudWatchロググループ・Lambda関数・event source mapping）とIAM関連2件（Lambda実行ロール一式、apiタスクロールへの新規ポリシー）に加え、既存の`aws_ecs_task_definition.api`の更新（環境変数追加による新リビジョン）と`aws_ecs_service.api`のin-place更新（新リビジョンの参照）だけであり、ALB・RDS・inventory/assistantのタスク定義など無関係なリソースには変更が無い。
- ADOT Lambda拡張（Collectorレイヤー）は、追加設定ファイルを持ち込まなくても既定の`config.yaml`のままX-Rayへトレースを転送する（後述「6. なぜそうなるのか」参照）。
- (*) **`order.event.process`が0msに見えることについて**: 実測例（2026-07-19）ではX-Ray上の所要時間表示が0msだったが、これは処理が失敗した・スキップされたことを意味しない。`internal/lambdahandler.Handle`が行う実処理はSQSメッセージのJSONパースとログ出力のみであり、実時間はミリ秒未満（サブミリ秒）である。X-Rayコンソールのスパン所要時間表示はミリ秒単位に丸めるため、0msという表示になるだけである。
- **`order.event.process`のツリー上の位置について**: `order.event.process`は`commerce-inventory`のときのような独立したサービス見出しの下には現れない。`order.event.publish`（SpanKind=Producer）の**リモート子スパン**としてそのままツリーにネストされる——サービスをまたぐ非同期の親子関係であっても、X-Rayのツリー表示は別ヘッダーを立てず、既存の系譜に子ノードを追加するだけである。したがって処理を実際に担ったサービス（`commerce-worker`）は、当該スパン行をクリックするか、トレースマップ上の対応ノードを開いて確認する必要がある（実測例・2026-07-19）。上記の0ms表示と合わせて、`order.event.publish`/`order.event.process`が見当たらない・別サービスのものと誤解する、という詰まりの原因になりやすいので、木を展開してリモート子スパンを探す・行クリックで帰属サービスを確認する、の2点を覚えておくとよい。

## 6. なぜそうなるのか

**メッセージ属性による伝播はx1と同じ、運び手のコードだけが違う**: 送信側（`services/api/internal/eventsqs/publisher.go`）は変わらず`otel.GetTextMapPropagator().Inject`で`traceparent`をSQSのMessageAttributesへ書き込む。受信側は、x1では`aws-sdk-go-v2`の`sqstypes.MessageAttributeValue`を読む`internal/consumer`のcarrierだったのに対し、本演習では`aws-lambda-go`の`events.SQSMessageAttribute`を読む`internal/lambdahandler`の**別のcarrier型**（`messageAttributeCarrier`、`handler.go`）が同じ役割を果たす。SDKが変わればGoの型は変わるが、`propagation.TextMapCarrier`という抽象と、それを介した`Extract`/`Inject`という手順自体は変わらない。

**ForceFlushが無いとスパンが消える**: Lambdaは呼び出しの合間で実行環境を凍結し、次の呼び出しで同じプロセスを再利用するか（ウォームスタート）どうかは保証されない。`services/worker/cmd/worker`（常駐プロセス）が採用する「バックグラウンドでエクスポートを続け、プロセス終了時に1回だけflushする」方式は使えない——凍結後にエクスポートを続ける保証された機会が無いためである。そこで`internal/lambdahandler.Handle`は**呼び出しのたびに**`ForceFlush`を呼ぶ（`defer`で登録し、`observability.FlushTimeout`＝5秒で打ち切る）。これ自体が本演習の学びどころであり、`handler.go`のコメントに明記されている。

**受信ループが消える理由**: event source mappingはAWSが管理するポーリングの仕組みで、SQSキューをポーリングし、メッセージが届いたらLambda関数を同期的に（バッチ単位で）呼び出す。x1のworkerが自分で書いていた「ReceiveMessage → 処理 → DeleteMessage」というループを、AWS側が肩代わりする。関数が`nil`を返せばそのバッチの全メッセージが削除され、エラーを返せばバッチ全体が可視性タイムアウト後に再配信される（`internal/lambdahandler.Handle`のコメントが述べる通り、本実装は部分バッチ失敗APIを使わないため、不正なメッセージ1件のために正常なメッセージまで再配信させないよう、常に`nil`を返す設計になっている——詳細は「7. 追加課題」）。

**ECSとLambdaのIAM構造の違い**: ECSは「ECS自身が必要とするもの（実行ロール: イメージ取得・ログ書き込み）」と「実行中のコンテナが必要とするもの（タスクロール: ADOTサイドカーのテレメトリー送信）」を別ロールに分けられる。Lambdaにはこの分割が無い——関数のランタイム本体も、同じ実行環境内で動くADOT拡張（Lambda Extension）も、Lambda自身が用意する「実行ロール」ただ1つを引き受ける。テレメトリー送信専用の別ID（ECSのタスクロールに相当するもの）を切り出す余地が構造的に無いため、X-Ray書き込み権限は他の全ての権限（SQS消費・ログ書き込み）と同じロールに同居せざるを得ない（`infra/aws/iam.tf`の`aws_iam_role.lambda_execution`直前のコメント参照）。

**apiのタスクロールが得る権限はテレメトリーではなく業務権限**: `infra/aws/iam.tf`の`order_events_publish`ポリシー（`sqs:CreateQueue`・`sqs:SendMessage`・`sqs:GetQueueUrl`）は、ADOTサイドカーのための`telemetry`ポリシーとは性質が違う——これはapiコンテナ自身（`services/api/internal/eventsqs.Publisher`）が業務ロジックとしてSQSを使うために必要な権限であり、テレメトリー横断関心とは別の理由でアプリコンテナにAWS権限が付く初めての例である。M14の「アプリコンテナにはAWS権限がゼロ」という観測結果（`m14-aws.md`§5・チェックリスト5番）は、テレメトリーに関しては本演習後も変わらない（X-Ray権限は相変わらずタスクロールだけ）が、業務機能がAWSのマネージドサービスを直接使うようになった時点でアプリコンテナにも相応の権限が要ることを本演習が示している。

**ADOT Lambda拡張のデフォルト挙動（公式ドキュメントで確認済み）**: [aws-observability/aws-otel-lambda](https://github.com/aws-observability/aws-otel-lambda/blob/main/adot/collector/config.yaml)が配布するデフォルト`config.yaml`は、`otlp`レシーバーを`localhost:4317`（gRPC）・`localhost:4318`（HTTP）で待ち受け、tracesパイプラインの出力先を`awsxray`に固定している。`services/worker/cmd/lambda/main.go`が「`OTEL_EXPORTER_OTLP_ENDPOINT`未設定時は`localhost:4317`」を既定にしているのは、この拡張が同じ実行環境内でまさにその場所を待ち受けているためであり、F1で立てた「追加設定なしでX-Rayへ届く」という前提は正しかった。なお同じデフォルト設定のmetricsパイプラインは`debug`（ログ出力のみ）を向いており、CloudWatchへは送られない——本演習のLambda実行ロールがCloudWatch EMF関連の権限（`logs:PutRetentionPolicy`等、ECSのタスクロールが持つもの）を含まないのは、単に「workerがカスタムメトリクスを記録しない」からだけでなく、デフォルト設定ではそもそもmetricsがCloudWatchへ書かれる経路になっていないためでもある。

**`aws_sqs_queue.order_events`が既定属性のままである理由（api起動時の`CreateQueue`が失敗しない理由）**: 一見、「TerraformとAPIが同じ属性でキューを作っているから」と早合点しがちだが、それは正確ではない。Terraformのaws providerは省略した属性にも自分のスキーマ既定値（例: `max_message_size`は262144バイト/256KiB）を必ず適用するのに対し、AWSのCreateQueue API自体の既定値はそれと異なる（`MaximumMessageSize`はAPIの素のデフォルトで1,048,576バイト/1MiBである）——つまり「Terraformが作るキューの属性」と「属性を何も指定しないCreateQueueリクエストが仮に作るキューの属性」は、そもそも一致していない。実際に効いている不変条件はもっと狭い場所にある: `services/api/internal/eventsqs.New`が発行する`CreateQueueInput`は**Attributesを一切指定しない**（`services/api/internal/eventsqs/publisher.go`）。AWSのCreateQueueドキュメントによれば、`QueueNameExists`エラーが返るのは「リクエストが指定した属性の値が、既存キューの属性と異なる場合」に限られる——リクエスト側が属性を何も指定していなければ比較対象自体が存在せず、この衝突は原理的に起こり得ない。したがってapiの起動時`CreateQueue`が成功するのは、Terraformが作るキューの属性とAPIの属性が「一致しているから」ではなく、APIのリクエストが「何も主張しないから」である。

## 7. 追加課題（任意）

- 本実装は部分バッチ失敗API（`ReportBatchItemFailures` / event source mappingの`FunctionResponseTypes: ["ReportBatchItemFailures"]`）を使わず、`internal/lambdahandler.Handle`は常に`nil`を返す設計になっている（`handler.go`のコメント参照）。そのため、5件のバッチのうち1件だけが不正なメッセージだった場合でも、残り4件が正常に処理済みであることに関わらず——実際には本実装はエラーを返さないため再配信自体は起きないが——もし仮に一部だけを失敗として報告できる設計に変更するなら、event source mapping側の設定変更（`FunctionResponseTypes`の指定）とハンドラ側の戻り値の両方をどう変える必要があるか、設計を検討してみる。何が今の設計より複雑になり、何が改善されるかを整理する。
- （x1の追加課題の延長）`.env`ではなくTerraformの`lambda_env`（`OTEL_EXPORTER_OTLP_ENDPOINT`）を変更し、存在しないエンドポイントを指定して再デプロイしたら、Lambda関数自体の応答（SQSメッセージの処理成否）にどう影響するかを予測してから確認する。テレメトリー障害が業務処理を止めないという設計（`observability.Setup`のフォールバックと`ForceFlush`失敗時の警告ログ）が、Lambdaでも変わらず成立するかを見る。

## 8. 現時点の実装状況（重要）

- 本演習は2026-07-19、フルリハーサルにより実AWS環境で検証済みである。実施した手順は次の通り: `tf-apply`（`enable_serverless=true`、`ap-northeast-1`、ADOTレイヤー`aws-otel-collector-arm64-ver-0-117-0:1`）→ `docker-build`（`linux/amd64`）＋ECR push（タグ`:m14`）→ SSMパラメータから`DATABASE_URL`を取得し`.env`へ反映 → `make migrate-up && make seed` → ECSサービスの安定化待ち → `POST /rest/orders`で201 → X-Rayでトレース確認 → `make tf-destroy`。観測されたスパン構成・所要時間の実測例は「5. 期待される観測結果」を参照。
  - `make tf-fmt`はクリーンであり、`make tf-validate`は`enable_serverless=false`（既定）・`true`いずれの状態でも、`infra/aws/dist/lambda-consumer.zip`（`make lambda-build`が生成するgitignore対象のビルド成果物）が**存在しない**状態を含めて通る。以前は`aws_lambda_function.order_events_consumer`の`source_code_hash`が`filebase64sha256(...)`を（この資源自身の`count`の値に関わらず）無条件に評価しており、`dist/`が無いフレッシュチェックアウトでは`enable_serverless=false`という既定状態のままでも`terraform validate`が失敗するという不具合があった。現在は`fileexists`によるガードで修正済みである（`infra/aws/serverless.tf`の該当コメント参照）。
  - 一方、「`enable_serverless=false`（既定）での`terraform plan`が既存M14ユーザーに対して差分ゼロになる」という主張については、2026-07-19のリハーサルでも実機確認していない——今回の`tf-apply`は`enable_serverless=true`のまま実行しており、`false`側の`plan`は取り直していない。この主張は依然としてTerraformの`count`の意味論（`count = 0`と評価された資源は1つも生成されず、比較すべき差分自体が存在し得ない、という言語仕様）から論理的に導いた推論のままであり、実機での`plan`実行による確認ではないことに注意する（M14フェーズBの`enable_serverless=false`側と同様、確認は今後の課題として残る）。
- 受講者がこの演習を実際に`tf-apply`まで進めた場合、実測結果が本ドキュメントの期待と食い違う箇所があれば、それは本ドキュメントの推定・記録が外れていた証拠として扱ってよい——[トラブルシューティング](../troubleshooting.md)と合わせて記録し、必要であればこのドキュメント自体の修正につなげてほしい（2026-07-19のリハーサルで見つかった食い違いはすでに本ドキュメントへ反映済みだが、リージョン・タイミング・データ量などの環境差により、さらに別の食い違いが出ることは十分あり得る）。
