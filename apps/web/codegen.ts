import type { CodegenConfig } from "@graphql-codegen/cli";

// TypeScript types are generated from the same schema file gqlgen uses, so
// the Go server and the web client can never disagree silently. Run via
// `npm run codegen` (or `make generate` at the repo root); the output is
// committed.
const config: CodegenConfig = {
  schema: "../../services/api/graph/schema.graphqls",
  documents: ["lib/graphql/operations.ts"],
  generates: {
    "lib/graphql/__generated__/types.ts": {
      // typescript-operations v6 is self-contained: it emits the input and
      // enum types the documents use. Only operation types are generated —
      // no runtime client; the fetch wrapper in lib/graphql/client.ts stays
      // hand-written and tiny.
      plugins: ["typescript-operations"],
      config: {
        // The Go side marshals DateTime as an RFC 3339 string.
        scalars: { DateTime: "string" },
      },
    },
  },
};

export default config;
