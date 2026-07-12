// Learner Gap G3's contract. After `make lab-reset-g3` these fail; the
// learner implements maskSensitiveText until they pass.
import { describe, expect, it } from "vitest";

import { maskSensitiveText } from "../src/masking.js";

describe("maskSensitiveText", () => {
  it("masks email addresses", () => {
    expect(maskSensitiveText("連絡先は alice@example.com です")).toBe(
      "連絡先は [EMAIL] です",
    );
  });

  it("masks API keys and bearer tokens", () => {
    expect(maskSensitiveText("key: sk-abcdef1234567890")).toBe("key: [SECRET]");
    expect(maskSensitiveText("Authorization: Bearer eyJhbGciOi.abc_def-123")).toBe(
      "Authorization: [SECRET]",
    );
    expect(maskSensitiveText("pk-lf-12345678 を使って")).toBe("[SECRET] を使って");
  });

  it("masks long digit sequences like card and phone numbers", () => {
    expect(maskSensitiveText("カード番号は 4111 1111 1111 1111 です")).toBe(
      "カード番号は [NUMBER] です",
    );
    expect(maskSensitiveText("電話は 090-1234-5678")).toBe("電話は [NUMBER]");
  });

  it("keeps short numbers and ordinary text", () => {
    expect(maskSensitiveText("注文3件、数量12個です")).toBe("注文3件、数量12個です");
  });

  it("masks multiple kinds in one text", () => {
    const input = "bob@example.com が sk-secret12345678 で 4111111111111111 を登録";
    expect(maskSensitiveText(input)).toBe("[EMAIL] が [SECRET] で [NUMBER] を登録");
  });

  it("leaves order UUIDs intact (needed for support answers)", () => {
    const id = "0d9f7a70-1111-2222-3333-444455556666";
    expect(maskSensitiveText(`注文 ${id} の件`)).toContain(id);
  });
});
