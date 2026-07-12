// LAB(G3): LLM入出力のマスキング関数を実装する。
//
// この関数は、Langfuseへ送るプロンプト・回答テキストが必ず通過する関門で
// ある（TRACE_CONTENT=true のときだけ内容が送られる）。テストは
// services/assistant/test/masking.test.ts にあり、
// `cd services/assistant && npx vitest run test/masking.test.ts`
// で実行できる。次の契約を満たすこと。
//
//  1. メールアドレスを [EMAIL] に置換する。
//  2. APIキーらしき文字列を [SECRET] に置換する:
//     - sk- / pk- で始まる8文字以上の英数字（OpenAI・Langfuse系キー）
//     - `Bearer <トークン>` の形のAuthorizationヘッダー値
//  3. 8桁以上の数字列（空白・ハイフン区切りを許す）を [NUMBER] に置換する
//     （カード番号・電話番号。数量のような短い数字は残す）。
//  4. 注文ID（UUID）は**そのまま残す** — サポート回答はUUIDを引用するため。
//     ヒント: 数字マスクがUUIDの数字部分を食わないよう、先にUUIDを退避
//     （プレースホルダー化）してから他のルールを適用し、最後に戻す。
//  5. それ以外のテキストは変更しない。
//
// 完成後は `git checkout -- services/assistant/src/masking.ts` で模範実装に
// 戻して `git diff` で比較できる。
export function maskSensitiveText(text: string): string {
  // LAB(G3): ここを実装する。
  return text;
}
