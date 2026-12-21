package config

// Config: {
//   // Web search & content retrieval - multi-provider with configurable groups
//   web: {
//     group: "default"
//     groups: {
//       default:  { search: ["searxng", "exa"], browser: "cloudflare" }
//       full:     { search: ["searxng", "exa", "tavily"], browser: "cloudflare" }
//       custom:   { search: ["tavily"],  browser: "cloudflare" }
//       offline:  { search: ["searxng"], browser: "local" }
//     }
//     search: {
//       dedup:      "heuristic"
//       synthesize: false
//     }
//     searxng: { base_url: "http://192.168.4.26:31902" }
//   }

//   // Typesense search backend connection
//   typesense: {
//     host: "http://192.168.4.26:31900"
//     // host: "http://localhost:8108"
//   }

//   // LLM providers and profiles
//   llm: {
//     providers: {
//       gomodel: {
//         provider: "openai"
//         base_url: "http://192.168.4.26:31343/v1"
//         auth: "none"
//         features: { embed: true, chat: true, rerank: true }
//       }
//     }
//     profiles: {
//       default: {
//         embedding:     { provider: "gomodel", model: "embedding" }
//         expansion:     { provider: "gomodel", model: "microllm" }
//         rerank:        { provider: "gomodel", model: "reranker" }
//         summarizing:   { provider: "gomodel", model: "general" }
//       }
//     }
//   }
// }
