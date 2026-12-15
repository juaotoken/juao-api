package billing_setting

// Built-in token prices use actual USD per million tokens. Keep new model
// defaults here instead of splitting them across the legacy ratio tables.
var builtinBillingExpr = map[string]string{
	// https://developers.openai.com/api/docs/pricing (Standard, 2026-09-09).
	// The Images API reports image output in output_tokens, normalized to c.
	"gpt-image-2":            `tier("standard", p * 5 + cr * 1.25 + img * 8 + img_cr * 2 + c * 30)`,
	"gpt-image-2.5-sunburst": `tier("standard", p * 5 + cr * 1.25 + img * 8 + img_cr * 2 + c * 30)`,
	"gpt-image-2.5-flare":    `tier("standard", p * 5 + cr * 1.25 + img * 8 + img_cr * 2 + c * 30)`,
	// https://ai.google.dev/gemini-api/docs/pricing (Standard, 2026-12-15).
	// Input $1.50 (text/image/video), text and thinking output $7.50, image
	// output $30.00. Gemini reports generated images as IMAGE candidate tokens
	// (completion_tokens_details.image_tokens), billed through img_o; 1K = 1120,
	// 2K = 1680, 4K = 3780 and 8K (Nano Banana 3 only) = 11340 tokens per image.
	"gemini-nano-banana-2.1": `tier("standard", p * 1.5 + c * 7.5 + img_o * 30)`,
	"gemini-nano-banana-3":   `tier("standard", p * 1.5 + c * 7.5 + img_o * 30)`,
	// https://developers.openai.com/api/docs/models/gpt-6-astra
	// Standard pricing; the long-context rates apply to the whole request.
	// Do not infer service-tier discounts from incoming request parameters:
	// channels filter service_tier by default, so it may not reach the upstream.
	"gpt-6-astra": `len <= 272000 ? tier("standard", p * 10 + c * 50 + cr * 1 + cc * 12.5) : tier("long_context", p * 20 + c * 75 + cr * 2 + cc * 25)`,
}
