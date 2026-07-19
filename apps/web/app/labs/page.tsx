"use client";

import { useSyncExternalStore } from "react";

import { LABS, type LabEntry } from "../../lib/labs-data";
import styles from "./page.module.css";

const STORAGE_PREFIX = "lab-guide:v1:";

// Shape persisted at localStorage key `lab-guide:v1:<id>` (Task B7). Keeping
// it as its own type (rather than reusing LabEntry) makes clear this is
// learner-entered state, independent from the LABS summary data.
type LabState = {
  predictions: Record<string, string>;
  observed: string;
  done: boolean;
};

function emptyState(): LabState {
  return { predictions: {}, observed: "", done: false };
}

function parseState(raw: string | null): LabState {
  if (!raw) {
    return emptyState();
  }
  try {
    const parsed = JSON.parse(raw) as Partial<LabState>;
    return {
      predictions:
        parsed.predictions && typeof parsed.predictions === "object"
          ? parsed.predictions
          : {},
      observed: typeof parsed.observed === "string" ? parsed.observed : "",
      done: Boolean(parsed.done),
    };
  } catch {
    return emptyState();
  }
}

// localStorage is an external store, and reading it during the very first
// client render (before hydration completes) would desync from the
// server-rendered (window-less) HTML. useSyncExternalStore is the mechanism
// React provides for exactly this: getServerSnapshot's emptyState() is used
// for SSR and the initial hydration pass, then React swaps to getSnapshot's
// real localStorage-backed value right after mount — without a manual
// setState-in-effect, which risks cascading renders and the SSR mismatch
// above.
const subscribers = new Map<string, Set<() => void>>();
const snapshotCache = new Map<string, { raw: string | null; state: LabState }>();

function storageKey(id: string): string {
  return `${STORAGE_PREFIX}${id}`;
}

function subscribe(id: string, onStoreChange: () => void): () => void {
  let set = subscribers.get(id);
  if (!set) {
    set = new Set();
    subscribers.set(id, set);
  }
  set.add(onStoreChange);
  return () => set.delete(onStoreChange);
}

function getSnapshot(id: string): LabState {
  const raw = window.localStorage.getItem(storageKey(id));
  const cached = snapshotCache.get(id);
  if (cached && cached.raw === raw) {
    return cached.state;
  }
  const state = parseState(raw);
  snapshotCache.set(id, { raw, state });
  return state;
}

function getServerSnapshot(): LabState {
  return emptyState();
}

// The only writer of `lab-guide:v1:<id>` (this screen), so updating the
// cache here and notifying subscribers keeps every LabCard reading the
// same id in sync without a round trip through localStorage's own (rare,
// cross-tab-only) "storage" event.
function writeState(id: string, updater: (prev: LabState) => LabState) {
  const next = updater(getSnapshot(id));
  const raw = JSON.stringify(next);
  window.localStorage.setItem(storageKey(id), raw);
  snapshotCache.set(id, { raw, state: next });
  subscribers.get(id)?.forEach((listener) => listener());
}

function LabCard({ lab }: { lab: LabEntry }) {
  const state = useSyncExternalStore(
    (onStoreChange) => subscribe(lab.id, onStoreChange),
    () => getSnapshot(lab.id),
    getServerSnapshot,
  );

  function updatePrediction(predId: string, value: string) {
    writeState(lab.id, (prev) => ({
      ...prev,
      predictions: { ...prev.predictions, [predId]: value },
    }));
  }

  function updateObserved(value: string) {
    writeState(lab.id, (prev) => ({ ...prev, observed: value }));
  }

  function updateDone(value: boolean) {
    writeState(lab.id, (prev) => ({ ...prev, done: value }));
  }

  return (
    <section data-testid={`lab-card-${lab.id}`} className={styles.card}>
      <h2>{lab.title}</h2>
      <p>{lab.goal}</p>
      <p className={styles.note}>
        正は <code>{lab.docPath}</code> を参照（この画面の内容は要約）。
      </p>

      <h3>手順（要約）</h3>
      <ol>
        {lab.steps.map((step, i) => (
          <li key={i}>{step}</li>
        ))}
      </ol>

      <h3>事前予測と実測結果</h3>
      <div className={styles.compare}>
        <div className={styles.compareColumn}>
          <h4>事前予測</h4>
          {lab.predictions.length === 0 ? (
            <p className={styles.note}>
              このラボに事前予測欄は無い（{lab.docPath} を参照）。
            </p>
          ) : (
            lab.predictions.map((p) => (
              <div key={p.id} className={styles.controls}>
                <label htmlFor={`lab-pred-${lab.id}-${p.id}`}>{p.prompt}</label>
                <input
                  id={`lab-pred-${lab.id}-${p.id}`}
                  data-testid={`lab-pred-${lab.id}-${p.id}`}
                  type="text"
                  value={state.predictions[p.id] ?? ""}
                  onChange={(e) => updatePrediction(p.id, e.target.value)}
                />
              </div>
            ))
          )}
        </div>

        <div className={styles.compareColumn}>
          <h4>実測結果</h4>
          <div className={styles.controls}>
            <label htmlFor={`lab-observed-${lab.id}`}>
              実行後に観測した値・挙動:
            </label>
            <textarea
              id={`lab-observed-${lab.id}`}
              data-testid={`lab-observed-${lab.id}`}
              rows={4}
              value={state.observed}
              onChange={(e) => updateObserved(e.target.value)}
            />
          </div>
        </div>
      </div>

      <details data-testid={`lab-expected-toggle-${lab.id}`} className={styles.expected}>
        <summary>期待される観測結果（実行後に開く）</summary>
        <ul>
          {lab.expected.map((item, i) => (
            <li key={i}>{item}</li>
          ))}
        </ul>
      </details>

      <p className={styles.note}>
        なぜそうなるのかは <code>{lab.docPath}</code> の「6. なぜそうなるのか」を参照。
      </p>

      <div className={styles.controls}>
        <label htmlFor={`lab-done-${lab.id}`}>
          <input
            id={`lab-done-${lab.id}`}
            data-testid={`lab-done-${lab.id}`}
            type="checkbox"
            checked={state.done}
            onChange={(e) => updateDone(e.target.checked)}
          />{" "}
          完了
        </label>
      </div>

      <p className={styles.note}>
        詰まった場合は{" "}
        {lab.checkpoint ? (
          <code>git checkout {lab.checkpoint}</code>
        ) : lab.id.startsWith("x") ? (
          // "x"-prefixed ids are additional (non-milestone) exercises —
          // there was never meant to be a checkpoint tag for them. (The
          // final fallback below is now unreachable: every mN entry has
          // carried a tag since checkpoint/m14 landed.)
          "追加演習（タグなし）"
        ) : (
          "タグなし（フェーズAのみ）"
        )}{" "}
        で確認できる。
      </p>
    </section>
  );
}

export default function LabsPage() {
  return (
    <main className={styles.main}>
      <h1>Lab Guide</h1>
      <p>
        docs/labs の各演習（M2〜M15、および追加演習x1・x2）の要約と、予測 → 実行 → 観察の学習用入力欄です。
        予測と実測値はブラウザのlocalStorageに保存され、リロードしても保持されます。
        期待される観測結果は答え合わせ用のため、実行して自分の結果を記入したあとに開くことを推奨します。
        本文の正はそれぞれの <code>docs/labs/*.md</code> にあり、この画面はその要約です。
      </p>

      {LABS.map((lab) => (
        <LabCard key={lab.id} lab={lab} />
      ))}
    </main>
  );
}
