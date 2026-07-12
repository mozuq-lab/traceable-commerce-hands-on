package loader

import (
	"context"

	"traceable-commerce/services/api/internal/catalog"
)

// LAB(G1): DataLoaderのbatch関数を実装する。
//
// この関数は、1リクエスト内で発生した商品IDのロード要求（keys）をまとめて
// 受け取り、次の4つを満たして結果を返す。テストは
// services/api/graph/loader/batch_test.go にあり、`go test ./graph/loader/`
// で実行できる。すべてのテストがgreenになれば完成。
//
//  1. 重複排除: keysに同じIDが複数含まれていても、fetch.ListByIDs へは
//     一意なIDだけを渡す。
//  2. 一括取得: fetch.ListByIDs の呼び出しは1回だけ。
//  3. 順序復元: 戻り値のスライスは keys と同じ長さ・同じ並び。
//     ListByIDs の結果順は keys の順と一致しないことに注意。
//  4. missing key処理: 見つからないIDは、その位置の errs に
//     catalog.ErrNotFound をwrapしたエラーを入れる。他のキーは巻き込まない。
//     fetch自体が失敗したら、全キーにそのエラーを返す。
//
// 完成後は `git diff` で模範実装（git checkout -- でいつでも復元可能）と
// 自分の実装を比較すること。
func batchProducts(ctx context.Context, fetch ProductFetcher, keys []string) ([]catalog.Product, []error) {
	// LAB(G1): ここを実装する。
	errs := make([]error, len(keys))
	for i := range errs {
		errs[i] = catalog.ErrNotFound // 仮実装: すべて見つからない扱いにしている
	}
	return make([]catalog.Product, len(keys)), errs
}
