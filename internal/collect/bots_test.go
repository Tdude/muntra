package collect

import "testing"

func TestClassifyBotKnownAgents(t *testing.T) {
	cases := []struct {
		ua       string
		name     string
		operator string
		category string
	}{
		{"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko); compatible; GPTBot/1.2; +https://openai.com/gptbot",
			"gptbot", "OpenAI", CatAICrawler},
		{"Mozilla/5.0 (compatible; ClaudeBot/1.0; +claudebot@anthropic.com)",
			"claudebot", "Anthropic", CatAICrawler},
		{"Mozilla/5.0 (compatible; PerplexityBot/1.0; +https://perplexity.ai/perplexitybot)",
			"perplexitybot", "Perplexity", CatAICrawler},
		{"Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)",
			"googlebot", "Google", CatSearch},
		{"CCBot/2.0 (https://commoncrawl.org/faq/)", "ccbot", "Common Crawl", CatAICrawler},
		{"facebookexternalhit/1.1", "facebookexternalhit", "Meta", CatSocial},
		{"Mozilla/5.0 (compatible; AhrefsBot/7.0; +http://ahrefs.com/robot/)",
			"ahrefsbot", "Ahrefs", CatSEO},
		{"curl/8.4.0", "curl", "", CatOther},
	}
	for _, c := range cases {
		name, operator, category := ClassifyBot(c.ua)
		if name != c.name || operator != c.operator || category != c.category {
			t.Errorf("ClassifyBot(%q) = (%q,%q,%q), want (%q,%q,%q)",
				c.ua, name, operator, category, c.name, c.operator, c.category)
		}
	}
}

// Google ships several agents whose names are prefixes of one another.
// Google-Extended (the AI opt-out crawler) must not be reported as Googlebot,
// which is why the signature list is ordered specific-first.
func TestClassifyBotPrefersSpecificGoogleAgents(t *testing.T) {
	name, _, category := ClassifyBot("Mozilla/5.0 (compatible; Google-Extended/1.0)")
	if name != "google-extended" {
		t.Errorf("Google-Extended classified as %q, want google-extended", name)
	}
	if category != CatAICrawler {
		t.Errorf("Google-Extended category = %q, want %q", category, CatAICrawler)
	}
}

// An agent acting for a person right now is a different thing from a corpus
// crawler, and the distinction is the whole point of the category column.
func TestClassifyBotSeparatesAgentsFromCrawlers(t *testing.T) {
	if _, _, cat := ClassifyBot("Mozilla/5.0 (compatible; ChatGPT-User/1.0; +https://openai.com/bot)"); cat != CatAIAgent {
		t.Errorf("ChatGPT-User category = %q, want %q", cat, CatAIAgent)
	}
	if _, _, cat := ClassifyBot("Mozilla/5.0 (compatible; GPTBot/1.2)"); cat != CatAICrawler {
		t.Errorf("GPTBot category = %q, want %q", cat, CatAICrawler)
	}
}

func TestClassifyBotUnknownStillCounted(t *testing.T) {
	name, operator, category := ClassifyBot("SomeNewThing-Bot/0.1")
	if name != "unknown-bot" {
		t.Errorf("name = %q, want unknown-bot", name)
	}
	if operator != "" {
		t.Errorf("operator = %q, want empty", operator)
	}
	if category != CatOther {
		t.Errorf("category = %q, want %q", category, CatOther)
	}
}

func TestLooksLikeBot(t *testing.T) {
	bots := []string{
		"",
		"Mozilla/5.0 (compatible; GPTBot/1.2)",
		"CCBot/2.0",
		"python-requests/2.31.0",
		"Some Crawler",
		"a spider of sorts",
		"curl/8.4.0",
	}
	for _, ua := range bots {
		if !LooksLikeBot(ua) {
			t.Errorf("LooksLikeBot(%q) = false, want true", ua)
		}
	}

	// Ordinary browsers must not be reported as bots: a false positive here
	// would put a real person in the bot table.
	humans := []string{
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 17_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.1 Mobile/15E148 Safari/604.1",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:121.0) Gecko/20100101 Firefox/121.0",
	}
	for _, ua := range humans {
		if LooksLikeBot(ua) {
			t.Errorf("LooksLikeBot(%q) = true, want false", ua)
		}
	}
}

func TestBearerEquals(t *testing.T) {
	if !bearerEquals("Bearer s3cret", "s3cret") {
		t.Error("prefixed token should match")
	}
	if !bearerEquals("s3cret", "s3cret") {
		t.Error("bare token should match")
	}
	if bearerEquals("Bearer wrong", "s3cret") {
		t.Error("wrong token must not match")
	}
	if bearerEquals("", "s3cret") {
		t.Error("empty header must not match")
	}
	if bearerEquals("Bearer s3cret", "") {
		t.Error("empty expected token must not match")
	}
}
