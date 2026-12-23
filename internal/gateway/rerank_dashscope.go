package gateway

// DashScope (Alibaba Cloud Model Studio, the Qwen AI platform) serves its
// rerank models, qwen3.7-text-rerank and its kin, on its own rerank API,
// not on the chat base's /rerank:
//
//	POST <root>/compatible-api/v1/reranks
//	{"model": …, "query": …, "documents": […]}
//	→ {"object":"list","results":[{"index":0,"relevance_score":0.44}]}
//
// answered in the shape Cohere, Jina and Voyage share, which
// serveRetrieval passes back as it came. The same key serves it
// (help.aliyun.com, "Text rerank API"; the caller of #11184 read both
// paths with one key). The chat base's /rerank answers 404 with an empty
// body, so a rerank on a Qwen provider was refused before ("404 Not
// Found: refused with no details", chengbot-ai). Embeddings stay where
// they were: DashScope serves /embeddings on the compatible-mode base.

import (
	"context"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// dashScopeRerank is whether p is asked for model, a rerank model, at
// DashScope's own rerank API: a key (not a subscription's account,
// another magpie or a plugin) of a DashScope provider, the model's id
// naming it a reranker ("rerank" in it, as DashScope's lists spell
// them: qwen3.7-text-rerank). Other retrievals, embeddings among them,
// and rerankers on other providers are asked as before.
func dashScopeRerank(p provider.Provider, model string) bool {
	if p.Account != nil || p.IsPlugin() || p.IsRemoteMagpie() || !dashScope(p) {
		return false
	}
	return strings.Contains(strings.ToLower(model), "rerank")
}

// dashScopeRerankAt asks DashScope's rerank model on its own
// /compatible-api/v1/reranks, the body as the caller sent it with the
// model id DashScope takes. The answer comes back in the callers' shape
// alone, so nothing is read out of it here.
func (j *jsonRetrieval) dashScopeRerankAt(p provider.Provider, model string) (*vendorAsk, string) {
	body, ctype, err := j.forModel(model)
	if err != nil {
		return nil, err.Error()
	}
	return &vendorAsk{
		url:   dashScopeRoot(p) + "/compatible-api/v1/reranks",
		body:  body,
		ctype: ctype,
		proto: provider.Chat,
		answer: func(_ context.Context, b []byte) ([]byte, string, int, int, error) {
			// answered in the callers' shape alone, passed on as it came
			return b, "application/json", retrievedTokens(b), 0, nil
		},
	}, ""
}
