// maskSensitiveText is the reference implementation for Learner Gap G3
// (run `make lab-reset-g3` to replace it with the exercise stub; restore
// with `git checkout -- services/assistant/src/masking.ts`).
//
// Every piece of LLM input/output leaves the process through this function
// before reaching Langfuse (and only when TRACE_CONTENT=true). Contract
// (enforced by test/masking.test.ts):
//   1. email addresses      → [EMAIL]
//   2. API keys / secrets   → [SECRET]  (sk-…, Bearer …, Langfuse-like keys)
//   3. long digit runs      → [NUMBER]  (8+ digits, allowing spaces/hyphens:
//      card and phone numbers; short numbers like quantities survive)
//   4. order UUIDs must survive untouched — support answers reference them;
//   5. everything else passes through unchanged.

const UUID =
  /[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/gi;
const EMAIL = /[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}/g;
// sk-… style API keys (OpenAI), pk/sk-lf-… (Langfuse), and Bearer tokens.
const API_KEY = /\b(?:sk|pk)-[A-Za-z0-9-]{8,}\b/g;
const BEARER = /\bBearer\s+[A-Za-z0-9._~+/-]+=*/g;
// 8+ digits, tolerating separators — card numbers, phone numbers.
const LONG_NUMBER = /\d(?:[ -]?\d){7,}/g;

export function maskSensitiveText(text: string): string {
  // Protect UUIDs first: their digit segments would otherwise be eaten by
  // the long-number rule, and the assistant must be able to echo order IDs.
  const uuids: string[] = [];
  const protectedText = text.replace(UUID, (match) => {
    uuids.push(match);
    // NUL delimiters cannot appear in real input text.
    return `\u0000${uuids.length - 1}\u0000`;
  });

  const masked = protectedText
    .replace(EMAIL, "[EMAIL]")
    .replace(BEARER, "[SECRET]")
    .replace(API_KEY, "[SECRET]")
    .replace(LONG_NUMBER, "[NUMBER]");

  return masked.replace(/\u0000(\d+)\u0000/g, (_, i: string) => uuids[Number(i)]);
}
