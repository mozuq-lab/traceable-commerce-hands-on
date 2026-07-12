# M9 — 障害注入とAPM的調査: コードを読む前に観測画面で絞り込む

## 1. 目的

意図的に注入した障害を、**コードを読まずに**観測画面（Jaegerのトレース検索・比較）だけで切り分ける訓練をする。調査結果は `docs/rca-template.md` に記録する。

## 2. 事前予測（記入欄）

各シナリオがトレース上で「どう見えるか」を予測して記入する。

- `n_plus_one`: 
- `db_slow`: 
- `inventory_slow`: 
- `inventory_error`: 
- `graphql_partial_error`: 

## 3. 手順

1. `make down && make up-core` で起動する（`INVENTORY_MODE=grpc` であること）。
2. ダッシュボードの「障害シナリオ」セレクタでシナリオを選び、GraphQLモードで表示する。シナリオごとに数回実行し、所要時間・DBクエリ数・エラーの有無を記録する。
3. Jaegerで `app.scenario=<シナリオ名>` をTags条件にして検索し、正常時のトレースと**並べて**比較する。
4. 以下の4つの調査課題を、それぞれRCAテンプレートに記録する。

### 調査課題（シナリオ名は見ずに、無作為に選んでもらうとより実戦的）

1. **注文作成のp95悪化**: シナリオを `db_slow` にして注文を数回作成し、「注文が遅い」という報告だけを頼りに、遅延の主要spanを特定する。
2. **HTTP 200なのに失敗**: `graphql_partial_error` でダッシュボードを表示し、HTTPステータスが200のままであることをNetworkタブで確認した上で、Jaegerで失敗した操作を見つける検索条件を作る。
3. **DBかgRPCか**: `inventory_slow` と `db_slow` をそれぞれ実行し、「どちらもダッシュボードが遅い」状態から、**トレースだけで**どちらの下流が遅いのか判別する。
4. **N+1と単純な遅いSQLの見分け**: `n_plus_one` と `db_slow` のトレースを比較し、「小さいspanの階段が並ぶ」型と「1つのspanが長い」型の違いを言語化する。

## 4. 実測結果（記入欄）

- 課題1の主要span / 課題2の検索条件 / 課題3の判別根拠 / 課題4の言語化:
- （RCAテンプレート4枚へのリンクまたは添付）

## 5. 期待される観測結果

- `db_slow`: `repository.products.batch_get`（またはDataLoader無効時は `repository.product.get` の列）が約300ms×クエリ数に伸びる。
- `inventory_slow`: `inventory.v1.InventoryService/GetStock` のclient/server spanが約2.5秒 — ただしdeadline(2s)が先に切れて `DEADLINE_EXCEEDED` になり、エラーとして観測される。
- `inventory_error`: 同RPCが即座に `Internal` で失敗し、GraphQLレスポンスは `INTERNAL` コードのエラーになる。
- `graphql_partial_error`: HTTPは200のまま、`errors[]` に `DEMO_FAILURE` と失敗したフィールドのpathが並ぶ。operation spanはエラー扱い。
- `n_plus_one`: DBクエリ数が跳ね上がり、トレースに小さな `repository.product.get` spanの階段が現れる（`db_slow` の「1本が長い」と対照的）。
- すべて `app.scenario` 属性で検索でき、`APP_ENV=production` ではヘッダーが無視される。

## 6. なぜそうなるのか

トレースは「どの区間に時間が消えたか」「エラーがどの層から発生したか」を構造として保存する。だから (1) 遅延は**支配的なspan**として、(2) N+1は**同型spanの繰り返し**として、(3) 下流障害は**そのサービスのspanのstatus**として、それぞれ異なる形で現れ、症状（遅い・失敗する）が同じでも原因を画面上で判別できる。`app.scenario` のような業務属性を付けるのは、「この検索条件を保存すればアラートになる」からで、これがメトリクス化（M10）への伏線となる。障害注入をヘッダー起動＋productionで無効にするのは、実環境で悪用されると自傷DoSになるためである。

## 7. 追加課題（任意）

- `INVENTORY_GRPC_TIMEOUT_MS` を3000にすると `inventory_slow` の見え方がどう変わるか予測してから試す（DEADLINE_EXCEEDEDではなく「遅い成功」になる）。
- 各シナリオについて「本番でこれが起きたときに最初に見るべき画面」を1つずつ決めておく。

詰まった場合は `git checkout checkpoint/m9` でこのマイルストーン完了時点へ戻れる。
