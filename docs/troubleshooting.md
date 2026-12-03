# トラブルシューティング

演習中によく詰まるポイントを「症状 → 原因 → 復旧」の3点セットで一覧にした参照資料である。読み物ではなくルックアップ用であり、該当する症状の項目だけを読めばよい。ここに載っていない問題は、まず`make down`で一度環境を止めてから`make up-core`でやり直すと解決することが多い。

## 1. `.env`に新しいキーが反映されない

- **症状**: 新しいマイルストーンで追加されたはずの環境変数（例: `GRAPHQL_PLAYGROUND_ENABLED`）が効いていない、または存在しないかのように振る舞う。
- **原因**: `make bootstrap`が実行する`cp -n .env.example .env`（`Makefile`）は「既存ファイルを上書きしない」`cp`のオプションであるため、`.env`を作成した後に`.env.example`へ追記されたキーは自動的には反映されない。
- **復旧**: `.env.example`と手元の`.env`を見比べ、不足しているキーを手動で追記する（`README.md`の「GraphQL」節に、`GRAPHQL_PLAYGROUND_ENABLED`を例にした同じ手順が書かれている）。

## 2. UIが空・データが出ない

- **症状**: `http://localhost:3000/`を開いてもユーザーやダッシュボードのデータが表示されない。
- **原因**: `make up-core`でスタック（Postgres・OTel Collector・Jaeger・API・inventory・assistant・Web）が起動していない、または`make migrate-up`・`make seed`が未実行でDBが空のまま。
- **復旧**: `make up-core`でスタックを起動し、`make migrate-up`と`make seed`を実行済みであることを確認する（`docs/labs/m2-rest-dashboard.md`の前提と同じ）。`make smoke`でヘルスチェックが通るかも合わせて確認する。

## 3. ポートが既に使われている（特に8082）

- **症状**: `make up-core`で起動しようとすると、assistantサービスのポート`8082`（`.env.example`の`ASSISTANT_PORT`）が使用中というエラーになる。
- **原因**: 直前の`make down`が`.run/*.pid`に記録されたPIDのプロセスを`kill`する仕組みのため、記録漏れやクラッシュ等で孤児プロセスが残っているとポートが解放されない（このリポジトリで実際に発生した事例）。
- **復旧**: `lsof -i :8082`で該当プロセスのPIDを特定し、`kill <PID>`で終了させてから`make up-core`をやり直す。他のポートで詰まった場合も同じ手順（`lsof -i :<ポート番号>`）で対応できる。

## 4. Jaegerで直近のトレースが見えない

- **症状**: リクエストを送った直後にJaeger UI（`http://localhost:16686`）で検索しても、そのトレースが出てこない。
- **原因**: トレースはBatchSpanProcessor（spanを1件ずつ即時送信せず、いったん貯めてまとめて送るOTelの仕組み。`services/api/internal/observability/observability.go`の`sdktrace.WithBatcher(exporter)`。`services/inventory`側も同様）経由でバッファされ、まとめてエクスポートされるため数秒の遅延がある。また、Jaeger（`compose.yaml`の`jaegertracing/jaeger`。v2の既定構成であるall-in-oneで動かしている）は永続化ボリュームを持たないインメモリ保存であるため、コンテナを再起動すると過去のトレースは失われる。
- **復旧**: 数秒待ってから再検索する。過去のトレースを再現したい場合はコンテナを再起動せず、対象の操作をもう一度実行してトレースを取り直す。

## 5. GraphQL Playgroundが404/405になる

- **症状**: ブラウザで`http://localhost:8080/graphql`を開いても表示されない、あるいはツールから叩くと405が返る。
- **原因**: `GET /graphql`（Playground UI）は`GRAPHQL_PLAYGROUND_ENABLED=true`かつ`APP_ENV`が`production`でないときにしか登録されない（`services/api/cmd/api/main.go`）。無効な状態では`POST /graphql`だけが登録されているため、`GET /graphql`は405 Method Not Allowedになる。
- **復旧**: `.env`の`GRAPHQL_PLAYGROUND_ENABLED`が`true`になっているか確認し、変更した場合はAPIを再起動する。クエリを実行したいだけであれば、Playground UIではなく`POST /graphql`にJSONボディで送る。

## 6. e2eテストが失敗する

- **症状**: `make test-e2e`がすぐにエラーで終わる、またはchromiumが見つからないと言われる。
- **原因**: `test-e2e`ターゲット（`Makefile`）は起動済みのスタックに対してPlaywrightを実行する設計であり、`make up-core`（および`make seed`）が前提になっている。また`tests/e2e`のchromiumは`make bootstrap`実行時にインストールされるため、個別に`tests/e2e`だけ用意した場合は未導入のことがある。
- **復旧**: 先に`make up-core`と`make seed`を実行してからテストを流す。chromium未導入なら`cd tests/e2e && npx playwright install chromium`を実行する（`Makefile`の`bootstrap`ターゲットと同じコマンド）。

## 7. `migrate`コマンドが見つからない

- **症状**: シェルで直接`migrate`と打つと`command not found`になる。
- **原因**: `make bootstrap`は`go install .../migrate@v4.19.1`を`$(go env GOPATH)/bin`へインストールするが、このディレクトリがシェルの`PATH`に含まれているとは限らない。`Makefile`の`migrate-up`/`migrate-down`ターゲット自身は`$(go env GOPATH)/bin/migrate`というフルパスの変数`MIGRATE`を使っているため、`make migrate-up`経由なら問題なく動く。
- **復旧**: `make migrate-up` / `make migrate-down`をそのまま使う。どうしても`migrate`を直接叩きたい場合は`$(go env GOPATH)/bin/migrate`とフルパスで起動するか、そのディレクトリを`PATH`に追加する。

## 8. Collector停止時に警告ログが出る

- **症状**: `docker compose stop otel-collector`でCollectorを止めると、APIやinventoryのログに送信失敗の警告（`"telemetry export problem"`、`services/api/internal/observability/observability.go`の`otel.SetErrorHandler`）が出続ける。
- **原因**: これは想定どおりの挙動である。テレメトリーのエクスポート失敗は業務処理を止めてはならないという設計（`AGENTS.md`「Business behavior must continue when telemetry export is unavailable.」）のとおり、警告ログとして記録されるだけでリクエスト処理自体は継続する。
- **復旧**: 対応不要。業務（ダッシュボード表示・注文作成など）が動き続けていることを確認できれば正常。詳しくは`docs/labs/m6-tracing-jaeger.md`の手順7、第03章（分散トレーシングの基礎）を参照。

## 9. 穴埋め課題（`LAB(...)`）から模範実装に戻れなくなった

- **症状**: G1〜G3のいずれかの穴埋め課題を進めているうちに手を付けられない状態になった。
- **原因**: 穴埋め課題は該当ファイル1本を意図的にスタブへ置き換える演習であり、元に戻す操作を忘れると自力で復元するのが難しい。
- **復旧**: `git checkout -- <対象ファイル>`で模範実装に戻す（G1: `services/api/graph/loader/batch.go`、G2: `services/api/internal/tracing/order_create.go`、G3: `services/assistant/src/masking.ts`）。もう一度課題状態からやり直したい場合は`make lab-reset-g1` / `make lab-reset-g2` / `make lab-reset-g3`（`Makefile`）でスタブを再導入できる。

## 10. `make tf-*`が失敗する

- **症状**: `make tf-init`や`make tf-plan`がエラーで終わる。
- **原因**: `make tf-*`はTerraformをローカルにインストールせず、`hashicorp/terraform`コンテナ内で実行する構成（`Makefile`の`TF`/`TF_TTY`変数）のため、Dockerが必須である。また`tf-plan`以降（`tf-plan`/`tf-apply`/`tf-destroy`）はAWS認証情報を必要とする一方、`tf-init`/`tf-fmt`/`tf-validate`は認証情報なしで実行できる。
- **復旧**: Dockerが起動していることを確認する。認証情報が必要な段階（`tf-plan`以降）では`~/.aws`（read-onlyでマウントされる）か`AWS_PROFILE`等の環境変数を用意する（`docs/labs/m14-aws.md`参照）。フェーズB（実デプロイ）はAWSアカウント・認証情報・課金の了承が必要なため、受講者にとって引き続き任意である。

## 11. m14演習（AWS）のあとローカル演習が動かない／演習中に`make migrate-up`がRDSに繋がらない

- **症状**: 2つの向きがある。(1) m14のフェーズBを終えたあとローカルで`make up-core`や`make migrate-up`を実行すると、意図せずAWSのRDSへ接続しようとする（遅い、またはローカルからは繋がらず失敗する）。(2) 逆に、m14のフェーズB実施中（RDSへ向けたいとき）に`make migrate-up`を実行すると`dial tcp [::1]:5433: connect: connection refused`で失敗する。
- **原因**: どちらも`.env`の`DATABASE_URL`が意図した接続先になっていないことに起因する。(1)はフェーズB作業でRDS向けの値に書き換えたまま、演習後にローカル用へ戻し忘れている。(2)は逆に、RDSへ向けるべきところが`.env.example`由来のローカル値（`localhost:5433`）のままで、かつローカルにPostgresが起動していない（`make up-core`を動かしていない、またはm14作業ではそもそも不要）ため接続を拒否される。
- **復旧**: (1)はローカル用の値（`postgres://commerce:commerce@localhost:5433/commerce?sslmode=disable`、`.env.example`参照）へ`.env`の`DATABASE_URL`を戻す。(2)はAWSのRDSへ向けたい場合、SSMパラメータ`/traceable-commerce/database-url`（`aws ssm get-parameter --name /traceable-commerce/database-url --with-decryption --query 'Parameter.Value' --output text`で取得できる、`infra/aws/data.tf`の`aws_ssm_parameter.database_url`）の値を`.env`へ書き込む。`DATABASE_URL=... make migrate-up`のようにコマンドの前に変数を置いても効かない点に注意（`Makefile`の`migrate-up`/`seed`ターゲットが内部で`.env`を`source`するため、後から読まれる`.env`の値が優先される）。詳しくは`docs/labs/m14-aws.md`手順5を参照。

## 12. デモスクリプトが`FAIL: API is not responding (http://localhost:8080/healthz)`になる

- **症状**: `scripts/demo/04-llm-support.sh`などを実行するとき、リモート（ALB等）を見せたいのに`FAIL: API is not responding (http://localhost:8080/healthz)`で止まる。
- **原因**: `scripts/demo/lib.sh`の`require_stack`が`API_BASE_URL`（既定`http://localhost:8080`）への疎通を先にチェックする。`04-llm-support.sh`は`ASSISTANT_BASE_URL`だけを見て動くわけではなく、このAPIチェックを他のデモスクリプトと同様に必ず通るため、`ASSISTANT_BASE_URL`しか設定していないと`API_BASE_URL`が既定のlocalhostのままとなり失敗する。
- **復旧**: `API_BASE_URL`と`ASSISTANT_BASE_URL`の両方を、`http://`スキーム付きで、同じターミナル・同じコマンド実行内で設定する。例: `API_BASE_URL=http://<ALBのDNS名> ASSISTANT_BASE_URL=http://<ALBのDNS名> ./scripts/demo/04-llm-support.sh`（ALBは`/assistant/*`だけをassistantサービスへ、それ以外をapiサービスへ振り分けるため、両方に同じホスト名を指定してよい）。

## 13. `ORDER_EVENTS_MODE=sqs`にしたのにローカルのキューへ届かない／APIが即終了する

- **症状**: x1演習（`docs/labs/x1-async-sqs.md`）で`.env`の`ORDER_EVENTS_MODE`を`sqs`にしたが、`ORDER_EVENTS_SQS_ENDPOINT`を未設定（空、コメントアウト、`.env.example`からの追記漏れなど）のまま起動してしまった場合。APIログの`order events mode`行に`mode=sqs`と一緒に`endpoint=aws-default`が出ているのが手掛かりになる。ローカル環境にAWS認証情報が無ければAPIはSQSクライアント初期化やキュー作成に失敗してすぐ終了する。一方、たまたまラップトップに（他プロジェクト用などの）AWS認証情報が設定されている環境では、意図せず実在のAmazon SQSへイベントが発行されてしまう可能性がある。
- **原因**: `services/api/cmd/api/main.go`は`ORDER_EVENTS_SQS_ENDPOINT`が空文字のとき、ローカルのSQS互換キュー（ElasticMQ）向けではなく実AWS向けの既定認証チェーン（`awsconfig.LoadDefaultConfig(ctx)`、認証情報・リージョンともにAWS SDKの既定解決に任せる）を組み立てる。この分岐はx2演習（`docs/labs/x2-aws-serverless.md`、ECSのタスクロール経由での実AWS接続）のために存在するものであり、ローカル開発でこの変数を未設定にすることは想定していない。
- **復旧**: `.env`の`ORDER_EVENTS_SQS_ENDPOINT`にElasticMQのURL（`.env.example`の既定値`http://localhost:9324`）を設定してからAPIを再起動する。起動ログの`order events mode`行が`endpoint=http://localhost:9324`になっていれば復旧できている。

## 14. AWSデプロイ後、`/healthz`は200なのに`/rest/users`が`{"error":"internal error"}`になる

- **症状**: m14フェーズB（またはx2）でECSデプロイ後、`curl "http://$ALB/healthz"`は200を返すのに、`curl "http://$ALB/rest/users"`が`{"error":"internal error"}`を返す。
- **原因**: RDSがまだmigrate/seedされていない。11番と同じく`.env`の`DATABASE_URL`をSSMの値へ差し替える作業が抜けたまま`make migrate-up && make seed`を実行すると、ローカルにPostgres（`make up-core`のスタック）が起動している環境ではそちらへ「成功」してしまうため、コマンド自体はエラーなく終わり気づきにくい——実体はRDSではなくローカルDBへ反映されている。
- **復旧**: まずCloudWatch Logs（`/ecs/traceable-commerce/api`）に`relation "users" does not exist`系のエラーが出ていることを確認して本症状だと確定させたうえで、11番と同じ手順（SSMパラメータ`/traceable-commerce/database-url`の値を`.env`の`DATABASE_URL`へ書き込み直し、`make migrate-up && make seed`）を実施する。ECSサービスの再起動は不要——RDSへ正しくmigrate/seedが反映された時点で、起動済みのECSタスクからのクエリがそのまま成功するようになる（詳細は`docs/labs/m14-aws.md`§4手順5を参照）。

## 15. 別のマシンからJaeger・Grafanaなどを開けない

- **症状**: Docker Composeを動かしているマシン自身のブラウザでは`http://localhost:16686`（Jaeger）や`http://localhost:3001`（Grafana）が開けるのに、同じネットワークの別のマシンから`http://<そのマシンのIPアドレス>:16686`で開こうとすると接続できない。
- **原因**: `compose.yaml`は全ポートを`127.0.0.1:<ポート>`の形で公開しており、そのマシン自身からの接続しか受け付けない。Grafanaは誰でも管理者として入れる設定、Jaeger・Prometheus・Tempo・Lokiには認証がない。全インターフェースへ公開すると、勉強会のWi-Fiなどで同じネットワークにいる他人もこれらを操作できてしまうため、意図的に閉じている。
- **復旧**: 別のマシンから見たい場合は、`compose.yaml`を書き換えず、SSHのポートフォワードを使う（例: `ssh -L 16686:localhost:16686 -L 3001:localhost:3001 <ユーザー>@<スタックを動かしているマシン>`のあと、手元のブラウザで`http://localhost:16686`を開く）。`127.0.0.1:`を外して全公開に戻すのは、認証のない管理画面をネットワークに晒すことになるので避ける。

## 16. `make up-plus`でGrafanaのLokiにログが出ない／Tempo・Grafanaのログに`error`や`deprecated`が出る

- **症状**: Grafana → Explore → Loki で`{service_name="commerce-api"}`を検索しても何も出ない。または`docker compose logs tempo`に`level=error`の行（`error calling scheduler ... no jobs found`、`error tailing WAL`）が、`docker compose logs grafana`に`auth.anonymous.org_role is deprecated`が出る。
- **原因**: Lokiへログを送るのは`make up-plus`のときだけである（Collectorのfan-out設定`infra/otel-collector-plus.yaml`の`file_log` receiverが`.run/*.log`を読む。`make up-core`ではログはファイルに書かれるだけ）。また、Docker Desktop（macOS）では、ホスト側のプロセスがファイルを開いたまま追記した内容は、そのファイルが閉じられるまでコンテナ側から見えない。そのため`Makefile`は各サービスの出力を`$(call log_to,…)`経由で1行ごとに開いて閉じながら書いている。サービスを`make`を使わずに`> .run/api.log`で手動起動すると、この仕組みを通らないので、Lokiに届かなくなる。Tempoの2種類のerrorは、単一プロセス構成のTempo 3で待機中に出る既知のログで、データが流れていれば実害はない。Grafana 13の警告は「匿名ユーザーは将来Viewerだけになる」という予告で、13.3.2では従来どおりAdminとして動く（M11のアラート演習もそのまま行える）。
- **復旧**: `make down && make up-plus`でサービスを起動し直し、数回リクエストしてから`curl -s http://localhost:3100/loki/api/v1/label/service_name/values`に`commerce-api`などが含まれることを確認する。Tempoのerrorは、Grafana → Explore → Tempo でトレースが検索できていれば無視してよい。
