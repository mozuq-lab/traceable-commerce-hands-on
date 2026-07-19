# M14 — AWS拡張: ローカル計装をX-Ray / CloudWatchへ接続する

> 関連テキスト: [第07章 可搬性とロックイン](../text/07-portability.md)

> このマイルストーンは2段階に分かれる。
> **フェーズA（AWSアカウント不要）**: コンテナ化とTerraform一式を用意し、`terraform validate` まで確認する。
> **フェーズB（AWSアカウントと認証情報が必要・課金あり）**: 実際にデプロイし、X-Ray / CloudWatchでサービス間トレースを確認する。
>
> **Terraformはローカルにインストールせず、`make tf-*` 経由でDockerコンテナ（`hashicorp/terraform`）内で実行する。**

## 1. 目的

これまでローカルのOpenTelemetry Collector → Jaeger/Tempoで見ていたトレースを、**アプリケーションの業務コードをほぼ変えずに**、AWSのマネージド可観測性（X-Ray / CloudWatch）へ送り替える。OpenTelemetryが標準化する範囲（＝移植できる部分）と、バックエンド固有の範囲（＝作り直す部分）の境界を、クラウド規模で再確認する。

## 2. 事前予測（記入欄）

- 予測: JaegerからX-Rayへ送信先を変えるために、アプリのGoコードに必要な変更は何行:
- 予測: アプリコンテナ自身に必要なAWS権限（IAM）は何:
- 予測の理由:

## 3. フェーズA（認証情報なしでできる）

1. サービスをコンテナ化してビルドする:

   ```sh
   make docker-build
   ```

   `services/*/Dockerfile` を読み、Goはdistroless、assistantはtsx実行であることを確認する。
2. Terraformを（コンテナ内で）初期化・整形・検証する:

   ```sh
   make tf-init
   make tf-validate
   ```

   `make tf-*` が `docker run hashicorp/terraform:1.9.8` のラッパーであることをMakefileで確認する（ローカルにterraformは不要）。
3. `infra/aws/` を読み、次の設計を追う:
   - `ecs.tf`: 各タスクに**ADOTサイドカー**が同居し、アプリは今までどおり `localhost:4317` へOTLPを送っているだけ。
   - `adot-config.yaml`: `infra/otel-collector.yaml` の双子。exporterが `awsxray` と `awsemf` になっているだけ。
   - `iam.tf`: X-Ray/CloudWatchへの書き込みに必要な最小限のaction（`xray:PutTraceSegments` 等）を持つのは**タスクロール（ADOTが使う）**だけ。アプリコンテナはAWS権限ゼロ。
4. 予測（手順2の設問）と突き合わせる。

## 4. フェーズB（AWSアカウント・認証情報・課金が必要）

> 実行前に必ず費用を確認すること。最小構成でもFargate×3・ALB・RDSが常時起動する。**演習後は必ず `make tf-destroy` で削除する。**

1. AWS認証を用意する（`aws configure` / SSO / 環境変数のいずれか）。`~/.aws` は `make tf-*` にread-onlyでマウントされ、`AWS_PROFILE` などの環境変数も引き渡される。
2. `infra/aws/terraform.tfvars` を作り、`allowed_client_cidr = "<自分のグローバルIP>/32"`（migrate/seedをローカルから流すため）と `region` を設定する。
3. インフラを作成する:

   ```sh
   make tf-plan     # 差分を確認
   make tf-apply    # 課金開始
   ```

4. ビルド済みイメージをECRへpushする。**Fargateはローカルの`docker images`を参照できず、必ずECRから取得するため、pushしない限り手順6のデプロイはイメージが見つからず失敗する。**

   ```sh
   # <registry> と各リポジトリURLは `terraform output ecr_repository_urls` の値
   # （<account_id>.dkr.ecr.<region>.amazonaws.com/traceable-commerce/{api,inventory,assistant}）から読む
   aws ecr get-login-password --region <region> \
     | docker login --username AWS --password-stdin <registry>

   docker tag traceable-commerce/api:m14       <ecr_repository_urls.api>:m14
   docker tag traceable-commerce/inventory:m14 <ecr_repository_urls.inventory>:m14
   docker tag traceable-commerce/assistant:m14 <ecr_repository_urls.assistant>:m14

   docker push <ecr_repository_urls.api>:m14
   docker push <ecr_repository_urls.inventory>:m14
   docker push <ecr_repository_urls.assistant>:m14
   ```

   **タグは必ず `m14`。** `infra/aws/variables.tf`の`image_tag`変数の既定値が`m14`で、`ecs.tf`の各タスク定義がそのタグのイメージを参照するため、`:latest`でpushしても使われない。

   **Apple Silicon（M1/M2など）を使っている場合の注意**: `infra/aws/ecs.tf`のタスク定義には`runtime_platform`の指定がなく、Fargateは既定でX86_64のタスクを起動する。Apple SiliconでビルドしたイメージはARM64になっているため、そのままpushして起動すると`exec format error`でコンテナが即座に落ちる。`DOCKER_DEFAULT_PLATFORM=linux/amd64 make docker-build`でx86_64向けに明示的にビルドし直してからタグ付け・pushする。

5. `DATABASE_URL`を本番のRDSへ向ける。完成形の接続文字列はTerraformがすでにSSMパラメータ`/traceable-commerce/database-url`（`SecureString`、`infra/aws/data.tf`の`aws_ssm_parameter.database_url`）へ保存済みなので、そこから取得する:

   ```sh
   aws ssm get-parameter \
     --name /traceable-commerce/database-url \
     --with-decryption \
     --query 'Parameter.Value' --output text
   ```

   取得した値を**`.env`の`DATABASE_URL`に直接書き込んで差し替える**（ローカル用の行は削除せずコメントアウトで残す）。`DATABASE_URL=... make migrate-up`のようにコマンドの前に変数を置いても効かない — `Makefile`の`migrate-up`/`seed`ターゲットは`WITH_ENV := set -o allexport; source .env 2>/dev/null || true; set +o allexport;`を実行しており、後から読み込まれる`.env`の値が優先されるため（`Makefile`参照）。差し替えたら:

   ```sh
   make migrate-up
   make seed
   ```

   **演習後は必ずローカル用の値へ戻すこと。** 戻し忘れると、次にローカルで`make up-core`や`make migrate-up`を実行したときに意図せずRDSへ接続してしまう（あるいはその逆に、まだRDS側へ切り替えていない状態でこの手順を実行すると`dial tcp [::1]:5433: connect: connection refused`のように失敗する）。症状と復旧は[トラブルシューティング](../troubleshooting.md)を参照。

6. ECSサービスを新しいイメージで更新し、安定するまで待つ:

   ```sh
   aws ecs update-service --cluster traceable-commerce --service api --force-new-deployment
   aws ecs update-service --cluster traceable-commerce --service inventory --force-new-deployment
   aws ecs update-service --cluster traceable-commerce --service assistant --force-new-deployment
   aws ecs wait services-stable --cluster traceable-commerce --services api inventory assistant
   ```

   **このAWS環境にはweb UI（`apps/web`）はデプロイされない。** ECRに積むイメージはapi/inventory/assistantの3つだけで、Next.jsのWebアプリはこのTerraformの対象外である。そのため「ダッシュボードが動く」ような確認はできない。動作確認はcurl、またはデモスクリプトの転用で行う。

   - curlで直接（`ALB`は`alb_dns_name`出力の値）:

     ```sh
     ALB=<alb_dns_nameの出力値>
     curl -s "http://$ALB/healthz"
     curl -s "http://$ALB/rest/users"
     # 注文を1件作成し、レスポンスヘッダーのX-Trace-IDを控える（手順7のX-Ray/CloudWatch確認で使う）
     curl -si -X POST "http://$ALB/rest/orders" \
       -H 'Content-Type: application/json' \
       -d '{"user_id":"<GET /rest/usersで得たid>","items":[{"product_id":"<GET /rest/productsで得たid>","quantity":1}]}'
     ```

   - デモスクリプトの転用: `API_BASE_URL`をALB向けに差し替えて実行できる。

     ```sh
     API_BASE_URL="http://$ALB" ./scripts/demo/01-rest-vs-graphql.sh
     ```

     ただし`04-llm-support.sh`は`API_BASE_URL`と`ASSISTANT_BASE_URL`の**両方**の指定が必要である（`require_stack`によるAPI疎通チェックを他のスクリプトと同様に先に通るため、`ASSISTANT_BASE_URL`だけでは`API_BASE_URL`が既定の`http://localhost:8080`のままになりFAILする）。**両方に`http://`スキームを付け、同じターミナル・同じコマンド実行で設定する**（環境変数はターミナルをまたいで引き継がれない）:

     ```sh
     API_BASE_URL="http://$ALB" ASSISTANT_BASE_URL="http://$ALB" ./scripts/demo/04-llm-support.sh
     ```

     ALBは`/assistant/*`だけをassistantサービスへ、それ以外をapiサービスへ振り分ける（`infra/aws/alb.tf`のリスナールール）ため、`API_BASE_URL`と`ASSISTANT_BASE_URL`に同じホスト名を指定してよい。デモスクリプトの出力に出るJaegerのURL（`http://localhost:16686/...`）は無視してよい — この文字列はローカル向けの固定リンクで、AWS環境のバックエンドはJaegerではなくX-Rayである。

7. 数回操作したのち、**X-Ray**でサービス間トレースを、**CloudWatch**（Logs: `/ecs/traceable-commerce/*`、Metrics: 名前空間 `TraceableCommerce`）でログとメトリクスを確認する。

   **X-Rayコンソールの探し方（2026-07-19のリハーサルで実際に迷った点）**: 単独の「X-Ray」コンソールは廃止の方向にあり、CloudWatchへ統合されつつある。AWSマネジメントコンソールでは、CloudWatchの左メニューにある「X-Ray トレース (X-Ray traces)」→「トレース」/「トレースマップ」からたどる（表記はコンソールの世代によって揺れがあり、「Application Signals」配下にまとめられている場合もある）。古い解説記事やスクリーンショットにある独立したX-Rayコンソールのリンクを探して見つからず詰まりやすいので、まずCloudWatchの左メニューを確認すること。

   **Trace IDの表記変換に注意**: アプリ／ADOTが扱うTrace IDはW3C形式の32桁16進数（例: `4bf92f3577b34da6a3ce929d0e0e4736`）だが、X-Rayコンソールが表示・検索に使うTrace IDは`1-{先頭8桁}-{残り24桁}`という形式（例: `1-4bf92f35-77b34da6a3ce929d0e0e4736`）である。手順6で控えたX-Trace-ID（W3C形式）でX-Rayコンソールを検索する際はこの変換が必要になる。CloudWatch Logsの`trace_id`フィールド（`services/api`・`services/inventory`の構造化ログ）はアプリが出すW3C形式のままなので、こちらは変換不要。

   CloudWatch Logs Insightsのクエリ例（ロググループに`/ecs/traceable-commerce/api`と`/ecs/traceable-commerce/inventory`の両方を選択すると、サービスをまたいだログが1つの結果に束ねられる — M10のtrace_id相関のクラウド版）:

   ```
   fields @timestamp, @message
   | filter trace_id = "<W3C形式の32桁trace_id>"
   | sort @timestamp asc
   ```
8. 確認が済んだら:

   ```sh
   make tf-destroy
   ```

## 5. 期待される観測結果

- アプリのGoコードの変更は実質ゼロ（`APP_ENV=aws` の1環境変数のみ）。送信先の切替はADOT設定（`adot-config.yaml`）で完結する — M11でJaeger↔Tempoを切り替えたのと同じ構図のクラウド版。
- アプリコンテナにはAWS権限が付いていない。X-Ray/CloudWatchへ書けるのはADOTサイドカー（タスクロール）だけ。
- X-Rayのサービスマップに `commerce-api` → `commerce-inventory`（gRPC）や `commerce-assistant` → `commerce-api`（GraphQL）が線でつながって見える。Trace ID（W3C）が保たれる。
- CloudWatch Logsでは、トレースと同じ `trace_id` でログを検索できる（M10の相関がそのまま効く）。

### 観測確認チェックリスト（フェーズB自己採点用）

「どこを見ればフェーズBの完了と言えるか」を次の5点で自己採点する:

1. **サービスマップの線**: X-RayのService Mapに `commerce-api → commerce-inventory`（gRPC）と `commerce-assistant → commerce-api`（GraphQL）の矢印が見える＝サービス間伝播が可視化されている（伝播の原理は第03章、gRPC境界の矢印は第05章、`commerce-assistant → commerce-api` の経路は第08章 LLMの可観測性）。
2. **トレースの可搬性**: 注文作成トレースのspan名・木構造が、M8でJaegerに見えたものと同じ（`order.create`の下に`inventory.reserve`のclient/server spanが並ぶ、等）。UIの見た目がJaegerとX-Rayで全く違うのに計装コードは1行も変えていないことに気づくのが本ラボの学びであり、その理由は本ドキュメント§6と第07章「可搬性とロックイン」が説明する。
3. **ログの相関**: CloudWatch Logs Insightsで同じ`trace_id`により複数サービス（api/inventory）のログが束ねられる（第06章 APMの三本柱と調査の型、M10の再現）。
4. **メトリクスの名前空間**: CloudWatchのカスタム名前空間 `TraceableCommerce` に `commerce.orders.created` 等のメトリクスが現れる（第06章 APMの三本柱と調査の型）。
5. **権限境界**: アプリコンテナ（api/inventory/assistant）にAWS権限が付いていないこと。`iam.tf`でX-Ray/CloudWatch権限を持つのはタスクロール（ADOTサイドカー用）だけであることを確認する（本ドキュメント§3・§6）。

## 6. なぜそうなるのか

OpenTelemetryはSDK・データモデル・OTLP転送までを標準化する。アプリはOTLPで「同居するCollector（ローカルではCompose上、AWSではサイドカー）」へ送り、そのCollectorがexporter設定で送信先を決める。だから送信先がJaegerでもX-Rayでも、アプリのコードは変わらない。逆に、X-Rayのサービスマップの見え方・サンプリングルール・CloudWatchのメトリクスフィルタやアラームといった**運用資産はバックエンド固有**で、移行時にはこちらが対象になる。権限をサイドカーに寄せるのは、テレメトリー送信という横断的関心をアプリのビジネスロジック（とその権限境界）から切り離すためで、これは可観測性を「業務を止めない付加物」として扱うAGENTS.mdの方針と一致する。

## 7. 追加課題（任意・フェーズBの発展）

計画書 §14 の「任意のサーバーレス演習」に対応する。**[x2-aws-serverless.md](x2-aws-serverless.md)として実装済み**——注文確定イベントをSQSへ送り、Lambda consumerで処理する構成（Terraformは`infra/aws/serverless.tf`、`enable_serverless`フラグでopt-in）と、非同期境界でのTrace Context伝播（message attribute）をX-Rayで確認する手順を用意している。取り組む場合はx2のドキュメントを参照する。

## 8. 現時点の実装状況（重要）

- フェーズBは2026-07-19に実施・検証済みである（コード変更ゼロを確認した上での実AWSデプロイ→X-Ray/CloudWatch観測→`make tf-destroy`）。
- `checkpoint/m14` タグ付与済み（フェーズA完了コミットに付与している — コード状態としてのM14完了地点は、AWSにしか存在しないインフラの実体ではなくコンテナ化とTerraform一式であるため）。
- 受講者にとってフェーズBは引き続き**任意**である（AWSアカウント・認証情報・課金の了承が必要なため）。
- サーバーレス演習（SQS/Lambda）のAWS版Terraformは[x2-aws-serverless.md](x2-aws-serverless.md)として実装済み（`enable_serverless`フラグのopt-in、既定は`false`で本ドキュメントのフェーズBに影響しない）。x2自体も2026-07-19、実際の`tf-apply`によるAWSデプロイとX-Ray/CloudWatch観測まで検証済みである（詳細はx2-aws-serverless.md §8参照）。ローカル版は[x1-async-sqs.md](x1-async-sqs.md)を参照。
