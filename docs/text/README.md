# 学習テキスト（Traceable Commerce Lab）

このディレクトリは、Traceable Commerce Lab の**講義テキスト（教科書パート）**である。

`docs/labs/` の演習書が実際に手を動かして確認するためのものであるのに対し、このテキストは演習に入る前に必要な**前提知識の地図**を与えることを目的とする。GraphQLのリゾルバー（クエリのフィールドごとにデータ取得を担当する関数）がどう動くか、OpenTelemetryのspan（一つの処理区間を表す記録単位）が何を表すか、といった概念を先に押さえておくことで、演習中に「手順はこなせたが何を確認しているのか分からない」状態を避けられる。演習書の側には手順・事前予測欄・期待される観測結果を書き、概念の解説はこのテキストに寄せるという役割分担である。

## 対象読者

Webアプリ開発（HTTP/REST、DB、JavaScriptまたはGoでの実装）の経験はあるが、次の技術要素は**初めて**という読者を対象とする。

- GraphQL
- gRPC
- OpenTelemetry
- APM（Application Performance Monitoring）
- LLM運用時の可観測性

これらの前提を満たす読者であれば、00章から読む必要はなく、既知の章を飛ばして構わない。

## 読み方

- 各章は10〜15分で読み切れる分量（1章あたりおおよそ2,000〜4,000字）を目安にしている。深く掘り下げるより、対応する演習に入るのに十分な地図を渡すことを優先する。
- 推奨の進め方は次の順である。

  1. 章を読む。
  2. 対応する演習（`docs/labs/`）を開き、**事前予測を記入してから**実施する。
  3. 演習後、章に戻って答え合わせをする。

  このハンズオン全体は「予測 → 実行 → 観察 → 説明」という学習ループを軸に設計されている（`docs/handson-plan.md` 4.1節参照）。予測と実測のズレこそが記憶に残る学習ポイントであるため、テキストを読んだ直後の記憶が新しいうちに予測を書き、その後で実測値と突き合わせるという順番が重要である。
- 途中の章から読み始めても構わないが、00→09の順に読むと、前の章で定義した用語や概念を後の章がそのまま前提にする構成になっているため、概念が積み上がりやすい。

## 目次

| # | 章 | 対応する演習（`docs/labs/`） |
| --- | --- | --- |
| 00 | [序章: なぜ「観測できること」が設計要件なのか](./00-introduction.md) | なし（環境構築はリポジトリルートの [README](../../README.md) を参照） |
| 01 | [RESTとGraphQL](./01-rest-and-graphql.md) | [m2-rest-dashboard.md](../labs/m2-rest-dashboard.md), [m3-graphql-vs-rest.md](../labs/m3-graphql-vs-rest.md) |
| 02 | [N+1とDataLoader](./02-n-plus-one.md) | [m4-n-plus-one.md](../labs/m4-n-plus-one.md), [m5-dataloader.md](../labs/m5-dataloader.md) |
| 03 | [分散トレーシングの基礎](./03-tracing-basics.md) | [m6-tracing-jaeger.md](../labs/m6-tracing-jaeger.md) |
| 04 | [GraphQL固有の観測](./04-graphql-observability.md) | [m7-graphql-observability.md](../labs/m7-graphql-observability.md) |
| 05 | [サービス境界とgRPC](./05-grpc-boundaries.md) | [m8-grpc-inventory.md](../labs/m8-grpc-inventory.md)（[x1-async-sqs.md](../labs/x1-async-sqs.md) は追加演習・非同期境界版） |
| 06 | [APMの三本柱と調査の型](./06-apm-investigation.md) | [m9-fault-injection.md](../labs/m9-fault-injection.md), [m10-logs-metrics.md](../labs/m10-logs-metrics.md) |
| 07 | [可搬性とロックイン](./07-portability.md) | [m11-tempo-grafana.md](../labs/m11-tempo-grafana.md)（[m14-aws.md](../labs/m14-aws.md) は任意・課金あり、[x2-aws-serverless.md](../labs/x2-aws-serverless.md) はM14フェーズB前提の追加演習・課金あり） |
| 08 | [LLMの可観測性](./08-llm-observability.md) | [m12-assistant-fake.md](../labs/m12-assistant-fake.md), [m13-openai-langfuse.md](../labs/m13-openai-langfuse.md) |
| 09 | [終章: 最終課題への挑み方](./09-final-exam-guide.md) | [m15-final-assignment.md](../labs/m15-final-assignment.md) |

## 関連文書

- [用語集](./glossary.md) — 全章の初出用語の一覧（一言定義と初出章つき）。
- [テレメトリー規約](../telemetry-contract.md) — span名・属性・メトリクス・ログに関する規約10項目を、理由と実装箇所つきで一覧にした参照資料。
- [トラブルシューティング](../troubleshooting.md) — 演習中によく詰まるポイントを「症状 → 原因 → 復旧」の3点セットで一覧にした参照資料。
- [RCAテンプレート](../rca-template.md) — 障害調査の結果をまとめる際のテンプレート。06章・09章で参照する。
- [ハンズオン全体計画](../handson-plan.md) — このリポジトリ全体の目的・マイルストーン構成・学習ループの設計根拠。
