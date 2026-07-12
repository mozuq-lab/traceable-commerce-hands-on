# M15 — 講師用解答（受講者は読まないこと）

`FINAL_FAULT` の3値と、それぞれの想定される発見経路・模範的な根本原因の説明。

## n_plus_one_regression

- **仕込み**: APIがDataLoaderのミドルウェアを装着しなくなる（`DATALOADER_ENABLED=true` のままなのに）。M5以前のnaiveパスが復活する。
- **症状**: GraphQLダッシュボードとアシスタント問い合わせがやや遅い。明細の多いユーザーほど顕著。
- **最短発見**: ダッシュボードの「DBクエリ数」が跳ね上がる（M4の基準値との比較）。Jaegerでは `repository.product.get` の階段が復活し、`repository.products.batch_get` が消えている。
- **根本原因の説明**: リクエスト単位のバッチングが失われ、商品取得が明細数に比例するクエリになった。設定値と実挙動の乖離（フラグはtrueなのに効いていない）に踏み込めれば満点。
- **再発防止の例**: `graphql_operation_duration` のp95アラート + 「クエリ数/リクエスト」のメトリクス化。

## inventory_deadline

- **仕込み**: APIのinventory gRPCクライアントのdeadlineが40msに短縮される（設定ファイル上は2000msのまま）。
- **症状**: 注文作成と在庫表示が**即座に**失敗する（遅くならないのがポイント — deadlineは速く失敗させる装置）。
- **最短発見**: Jaegerで `inventory.v1.InventoryService/ReserveStock` のclient spanが約40msでエラー終了、statusが `DEADLINE_EXCEEDED`。server span側は正常に見える（処理が完走する前に打ち切られる）。`commerce_orders_failed_total{reason="internal"}` が増える。
- **根本原因の説明**: クライアント側deadlineがRTT+処理時間より短い。M8の「deadlineは伝播する」を踏まえ、どちら側の設定かを切り分けられているかを見る。
- **再発防止の例**: deadline設定の下限バリデーション、`rpc_client_duration` とエラー率のダッシュボード。

## assistant_guessing

- **仕込み**: アシスタントのproviderが、ツール失敗時に「発送済み」と**推測で断定**するようになる。
- **症状**: HTTPもトレースも一見正常。存在しない注文IDや在庫サービス停止時に、もっともらしい誤案内が返る（苦情の原因）。
- **最短発見**: Jaegerで `tool.get_order_status` が `tool.ok=false` のエラーspanなのに、リクエスト全体は200で回答が返っている、という**矛盾**。Langfuse設定済みなら `status_grounded=0` / `tool_success=0` のスコアが直接示す。
- **根本原因の説明**: LLM層が「ツールの失敗を無視して生成を続ける」品質障害であり、インフラの信号（ステータスコード・レイテンシ）には一切出ない。可観測性の最後のピースが品質評価である、というM13の主題に接続できれば満点。
- **再発防止の例**: `status_grounded` スコアの継続監視、ツール失敗時は生成を打ち切るガードの実装。

## 採点の観点

1. 観測データが先、コードは検証 — RCAの主張すべてにTrace ID/メトリクス名が付いているか。
2. 正常系との対比を示しているか（異常だけ見て断定していないか）。
3. 直接原因と根本原因を区別しているか。
4. 再発防止が「気をつける」ではなく、アラート条件や構造的ガードになっているか。
