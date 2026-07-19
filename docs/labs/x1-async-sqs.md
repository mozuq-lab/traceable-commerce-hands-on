# x1 — SQSを使った非同期トレース（追加演習）

> 関連テキスト: [第05章 サービス境界とgRPC](../text/05-grpc-boundaries.md)

> これはマイルストーンではない**追加演習**である（`checkpoint/x1`のようなタグは存在しない）。M8でgRPCという同期の境界を越えるトレース伝播を確認したのに続き、本演習ではキューを挟んだ**非同期**の境界でも同じ仕組みが成立することを確認する。

## 1. 目的

注文作成後に発行される「注文作成イベント」がSQS互換キュー（ElasticMQ）を経由してworkerサービスに届いたとき、非同期境界（キュー越し）でもトレースが繋がることを観察し、`traceparent`がメッセージ属性で運ばれる仕組みを理解する。

## 2. 事前予測（記入欄）

実行する前に、結果を予測して記入する。

- 予測: 注文作成のTrace IDと、workerのログに出る`trace_id`は同じか違うか:
- 予測: Jaegerのトレースにworkerのspanは現れるか:

## 3. 手順

1. `make up-async` を実行する（前提: `make migrate-up`・`make seed`が済んでいること）。これは`make up-core`一式に加えて、ElasticMQコンテナ（`softwaremill/elasticmq-native:1.7.1`、ポート9324）と、新しい`services/worker`プロセス（ヘルスチェック `http://localhost:8083/healthz`）を起動する。

   **既知の詰まりポイント**: この直後にworker（またはAPI）がすぐ終了することがある。workerは起動時、設定に関わらず**無条件で**ElasticMQへ`CreateQueue`を1回だけ叩き、失敗してもリトライせずその場でエラー終了する（`services/worker/cmd/worker/main.go`）。APIの方は`ORDER_EVENTS_MODE=sqs`のとき（手順2で設定する）に限り、起動時に同じ`CreateQueue`を叩いて同様に即終了する（`services/api/internal/eventsqs/publisher.go`の`New`）。リトライしないのは「タイムアウト必須・自動リトライなし」という第05章§4・§5の設計方針と同じ理由（迂闊なリトライより、失敗を早く・はっきり返す）による。つまりElasticMQコンテナがポート待受けを始める前にworker/APIが起動を試みると、その場でエラー終了する。復旧は`make up-async`を再実行するか、詰まった方のプロセスだけ再起動する（例: `kill $(cat .run/worker.pid); cd services/worker && go run ./cmd/worker`）。なお`up-async`ターゲットはElasticMQを先に起動して:9324の疎通を確認してから、API・workerを含む残りのスタックを起動するようになったため、`make up-async`経由の起動では通常発生しない——手動でプロセスを起動し直す場合にのみ注意すればよい。これとは別の原因として、`ORDER_EVENTS_SQS_ENDPOINT`自体が未設定（空）のまま`ORDER_EVENTS_MODE=sqs`にしてしまった場合は、コンテナの起動待ちとは無関係にAPIが実AWS向けの経路へ分岐してしまう——[トラブルシューティング13番](../troubleshooting.md)を参照。

2. `.env`を開き、`ORDER_EVENTS_MODE`を確認する。既定は`off`——この演習に入るまでコアスタック（M2〜M15）の挙動に一切影響を与えないための既定値である。演習用に`ORDER_EVENTS_MODE=sqs`へ変更し、`make down && make up-async`でスタック全体を再起動する（`.env`の変更はプロセス起動時にしか読まれないため）。
3. 注文作成に使う実在のユーザーID・商品IDを控える（`curl http://localhost:8080/rest/users`・`curl http://localhost:8080/rest/products`、M9などと同じ手順）。
4. 注文を作成する。画面（`/order`）から作成してもよいし、直接curlしてもよい:

   ```sh
   curl -si -X POST http://localhost:8080/rest/orders \
     -H 'Content-Type: application/json' \
     -d '{"user_id":"<控えたユーザーID>","items":[{"product_id":"<控えた商品ID>","quantity":1}]}'
   ```

5. レスポンスヘッダーの`X-Trace-ID`を控える。
6. `.run/worker.log`を確認し、`order event processed`を含む行の`trace_id`が手順5のTrace IDと一致することを確認する:

   ```sh
   grep 'order event processed' .run/worker.log
   ```

7. Jaeger（`http://localhost:16686`）で手順5のTrace IDを開き、同一トレース内に`order.event.publish`（commerce-api、SpanKind=Producer）と`order.event.process`（commerce-worker、SpanKind=Consumer）の2つのspanが並んでいることを確認する。開始時刻の差がキュー越しのわずかな遅延を表す。
8. `./scripts/demo/05-async-trace.sh`を実行し、手順3〜7と同じ流れ（healthzチェック → 注文作成 → Trace ID表示 → キューが空になったことの確認 → Jaegerリンク表示）が自動再現されることを確認する。workerログとの突き合わせだけは手順6と同様に自分の手で行う——スクリプトは別プロセスの標準出力である`.run/worker.log`を直接は検証しない（このスクリプトが検証できる範囲と、目視で確認する範囲を分けている）。
9. グレースフルデグラデーションを確認する。`docker compose stop elasticmq`でキューを止めた状態で、もう一度手順4と同じ注文作成curlを実行する。注文はそれでも**成功**（HTTP 201）し、APIのログに`order event publish failed`という警告が1行出るだけであることを確認する（`services/api/internal/eventslog/publisher.go`）。確認後は`docker compose start elasticmq`（またはトレース継続性を再確認したいなら`make up-async`の再実行）で復旧する。

## 4. 実測結果（記入欄）

- 注文作成時のTrace ID:
- workerログの`trace_id`（手順6）:
- Jaegerで確認したspanの並び（`order.event.publish`→`order.event.process`の時間差）:
- `docker compose stop elasticmq`中に注文作成した結果（HTTPステータスとAPIログの警告文言）:

## 5. 期待される観測結果

- 手順5（注文作成レスポンスの`X-Trace-ID`）と手順6（workerログの`trace_id`）は**完全に一致**する。worker側は新しいTraceを始めているのではなく、APIが発行したTraceの続きとしてspanを開始している。
- Jaegerのトレースに`order.event.publish`（Producer、commerce-api）→`order.event.process`（Consumer、commerce-worker）の順で2つのspanが並び、両方とも同じTrace IDを共有する。
- `scripts/demo/05-async-trace.sh`は、注文作成から数秒以内にキューの深さ（ElasticMQの`ApproximateNumberOfMessages`）が0へ戻ることを確認できる——workerがメッセージを受信・削除した状況証拠である（結果整合な近似値であり、これ単体では確定的な証明にはならないため、手順6のログ突き合わせと合わせて確認する）。
- `docker compose stop elasticmq`中の注文作成はHTTP 201のまま成功し続け、APIログに`order event publish failed`という警告が出るだけで、注文レコード自体は正常に作成される。M8のgRPC呼び出し失敗時と同じく、telemetryやメッセージング基盤の障害が業務処理を止めないという本リポジトリ一貫の設計方針（`AGENTS.md`）の非同期版である。
- 万一メッセージ本文が壊れていた場合、worker側は`order.event.process`spanをエラー記録した上で警告ログを出し、そのままメッセージを削除する（`services/worker/internal/consumer/consumer.go`の`process`関数）——不正なメッセージは再解析しても永久に失敗するため、無限リトライにせず一度で打ち切る設計である。

## 6. なぜそうなるのか

**メッセージ属性による伝播**: 第03章で説明したHTTPヘッダー経由の`traceparent`伝播と同じ仕組みが、運搬経路をキューのメッセージ属性に変えて使われている。送信側（`services/api/internal/eventsqs/publisher.go`）は`otel.GetTextMapPropagator().Inject`で現在のspan contextをSQSの`MessageAttributes`へ書き込み、受信側（`services/worker/internal/consumer/consumer.go`）は同じPropagatorの`Extract`で読み戻す。どちらも`propagation.TextMapCarrier`という共通インターフェースに沿ったアダプター（`messageAttributeCarrier`）を介しており、HTTPヘッダーがメッセージ属性に置き換わっただけで、伝播の仕組み自体はSDKレベルで共通である。

**same-trace継続 vs span linkの2モデル**: 非同期境界を跨ぐ計装には大きく2つの選択肢がある。(1) 抽出したcontextをそのまま親として次のspanを開始する「remote parent」方式（本演習で採用: 同一Trace IDが継続する）と、(2) 新しいTraceを開始しつつ、元のspanへの参照だけを`span link`として残す方式である。本演習が(1)を選んだのは、学習目的では「1回の注文フローを1つのトレースとして最初から最後まで追える」ことの教育的価値が高いためである。一方、実運用でキューが多対多・ファンアウトする場合（1メッセージが複数の下流処理を起動する、あるいは1つのconsumerが多数の異なる生成元のメッセージをバッチ処理する場合など）は、1つのTraceが際限なく肥大化したり「そのメッセージ処理に要した時間」という単位が曖昧になったりするため、span linkの方が適切なことが多い。どちらを選ぶかは「1つのトレースとして扱いたい処理のまとまりをどこで区切るか」という設計判断であり、正解が一意に決まる話ではない。

**実AWSでの対応**: ローカルのElasticMQは、Amazon SQSと同じAPI（本演習で使ったquery protocolを含む）を実装したSQS互換のサーバーである。実運用ではこの位置にAmazon SQSそのものが来る。本演習のworker（ポーリング型のconsumerプロセス）に対応する実AWSの選択肢はAWS Lambda + SQS event source mapping（AWS側がポーリングとinvokeを肩代わりする構成）で、traceparentをメッセージ属性に載せる／読み戻すという計装原理自体は変わらない。これは`docs/labs/m14-aws.md`のフェーズB（実際にAWSへデプロイし、X-Ray/CloudWatchでサービス間トレースを確認する）の先にある発展であり、**[x2-aws-serverless.md](x2-aws-serverless.md)として実装済み**である（Terraformは`enable_serverless`フラグでopt-in、既定は`false`）。M14フェーズB経験者向けの追加演習として取り組める。

## 7. 追加課題（任意）

- `.env`の`TRACE_SAMPLER_RATIO`を`0.0`に設定してAPI・workerを再起動し（`make down && make up-async`）、注文を数件作成する。先に予測してから確認する: producer側のspan（`order.event.publish`）が記録されなかったとき、consumer側のspan（`order.event.process`）はどうなるか。テレメトリー規約9番（[docs/telemetry-contract.md](../telemetry-contract.md)）が説くParentBasedサンプラーの「親のサンプリング決定を子が引き継ぐ」効果が、プロセス内だけでなくキューを挟んだ非同期境界でも成立するかどうかを、実際に確かめる。

詰まった場合、本演習にはチェックポイントタグが無い（マイルストーンではなく追加演習のため）。`make down && make up-async`でスタックを起動し直すか、上の「3. 手順」の該当ステップからやり直すこと。
