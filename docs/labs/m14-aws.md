# M14 — AWS拡張: ローカル計装をX-Ray / CloudWatchへ接続する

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
   - `iam.tf`: `xray:*` / `logs:*` を持つのは**タスクロール（ADOTが使う）**だけ。アプリコンテナはAWS権限ゼロ。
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

4. 出力の `ecr_repository_urls` を使って、ビルド済みイメージにタグを付けてECRへpushする（`aws ecr get-login-password | docker login ...` → `docker tag` → `docker push`。手順はplanの出力とREADME参照）。
5. `rds_endpoint` を使い、ローカルから `DATABASE_URL` を差し替えて `make migrate-up && make seed` を実行する。
6. ECSサービスを更新（新イメージで再デプロイ）し、`alb_dns_name` にアクセスしてダッシュボード/アシスタントが動くことを確認する。
7. 数回操作したのち、**X-Ray**（コンソール → X-Ray → Traces / Service map）でサービス間トレースを、**CloudWatch**（Logs: `/ecs/traceable-commerce/*`、Metrics: 名前空間 `TraceableCommerce`）でログとメトリクスを確認する。
8. 確認が済んだら:

   ```sh
   make tf-destroy
   ```

## 5. 期待される観測結果

- アプリのGoコードの変更は実質ゼロ（`APP_ENV=aws` の1環境変数のみ）。送信先の切替はADOT設定（`adot-config.yaml`）で完結する — M11でJaeger↔Tempoを切り替えたのと同じ構図のクラウド版。
- アプリコンテナにはAWS権限が付いていない。X-Ray/CloudWatchへ書けるのはADOTサイドカー（タスクロール）だけ。
- X-Rayのサービスマップに `commerce-api` → `commerce-inventory`（gRPC）や `commerce-assistant` → `commerce-api`（GraphQL）が線でつながって見える。Trace ID（W3C）が保たれる。
- CloudWatch Logsでは、トレースと同じ `trace_id` でログを検索できる（M10の相関がそのまま効く）。

## 6. なぜそうなるのか

OpenTelemetryはSDK・データモデル・OTLP転送までを標準化する。アプリはOTLPで「同居するCollector（ローカルではCompose上、AWSではサイドカー）」へ送り、そのCollectorがexporter設定で送信先を決める。だから送信先がJaegerでもX-Rayでも、アプリのコードは変わらない。逆に、X-Rayのサービスマップの見え方・サンプリングルール・CloudWatchのメトリクスフィルタやアラームといった**運用資産はバックエンド固有**で、移行時にはこちらが対象になる。権限をサイドカーに寄せるのは、テレメトリー送信という横断的関心をアプリのビジネスロジック（とその権限境界）から切り離すためで、これは可観測性を「業務を止めない付加物」として扱うAGENTS.mdの方針と一致する。

## 7. 追加課題（任意・フェーズBの発展）

計画書 §14 の「任意のサーバーレス演習」に対応する。**未実装**なので、取り組む場合は自分で設計・追加する。

- 注文確定イベントをSQSへ送り、Lambda consumerで通知処理を行う。
- 非同期境界でTrace Contextをmessage attributeへ伝播し、同期のparent-childと非同期のspan linkの違いをX-Rayで比較する。

## 8. 現時点の実装状況（重要）

- フェーズAのみ実装済み。`make docker-build`（3イメージ）と `make tf-validate`（コンテナ内）まで確認済み。
- フェーズB（`terraform apply` 以降、X-Ray/CloudWatchでの実観測）は**未実施**。AWS認証情報と課金の了承が必要なため。したがって本マイルストーンには `checkpoint/m14` タグを付けていない。
- サーバーレス演習（SQS/Lambda）のTerraformは未作成。
