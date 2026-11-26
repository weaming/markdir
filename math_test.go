package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func renderMarkdownForTest(t *testing.T, src string) string {
	t.Helper()
	var buf bytes.Buffer
	if err := md.Convert([]byte(src), &buf); err != nil {
		t.Fatalf("md.Convert failed: %v", err)
	}
	return buf.String()
}

func TestMathInlinePreservesTeX(t *testing.T) {
	input := strings.Join([]string{
		"对数曝光 $\\log_{10}(E)$ 与 $\\gamma_{\\text{sys}} = \\gamma_{\\text{neg}} \\times \\gamma_{\\text{print}} \\approx 1.2\\text{–}1.4$。",
		"",
		"导数 $\\Delta D'(0) = \\gamma$，不等式 $x < 0$。",
		"",
		"#### 3. $C^2$ 光化学对数密度曲线",
	}, "\n")

	out := renderMarkdownForTest(t, input)

	mustContain := []string{
		`<span class="math-inline">\log_{10}(E)</span>`,
		`<span class="math-inline">\gamma_{\text{sys}} = \gamma_{\text{neg}} \times \gamma_{\text{print}} \approx 1.2\text{–}1.4</span>`,
		`<span class="math-inline">\Delta D&#39;(0) = \gamma</span>`,
		`<span class="math-inline">x &lt; 0</span>`,
		`<h4>3. <span class="math-inline">C^2</span> 光化学对数密度曲线</h4>`,
	}
	for _, want := range mustContain {
		if !strings.Contains(out, want) {
			t.Errorf("expected output to contain %q\ngot:\n%s", want, out)
		}
	}

	if strings.Contains(out, "<em>") {
		t.Errorf("underscores inside math should not become <em>:\n%s", out)
	}
	if strings.Contains(out, "’") {
		t.Errorf("apostrophe inside math should not be converted by typographer:\n%s", out)
	}
}

func TestMathBlockSingleAndMultiLine(t *testing.T) {
	input := strings.Join([]string{
		`$$\Delta D(x) = \begin{cases} L_{\text{sh}} \cdot \dfrac{u}{(1 + u^{p_{\text{sh}}})^{1/p_{\text{sh}}}}, & u = \dfrac{\gamma x}{L_{\text{sh}}},\quad x \ge 0 \\[10pt] -L_{\text{toe}} \cdot \dfrac{v}{(1 + v^{p_{\text{toe}}})^{1/p_{\text{toe}}}}, & v = \dfrac{\gamma (-x)}{L_{\text{toe}}},\quad x < 0 \end{cases}$$`,
		"单行块公式后紧跟段落",
		"",
		"$$",
		`\begin{aligned}`,
		`a &= b \\`,
		`c &= d`,
		`\end{aligned}`,
		"$$",
		"多行块公式后紧跟段落",
	}, "\n")

	out := renderMarkdownForTest(t, input)

	if !strings.Contains(out, `<div class="math-block">\Delta D(x) = \begin{cases}`) {
		t.Errorf("single-line math block not rendered properly:\n%s", out)
	}
	if !strings.Contains(out, `\\[10pt]`) {
		t.Errorf("double backslash inside math block was eaten:\n%s", out)
	}
	if !strings.Contains(out, `&amp; u =`) || !strings.Contains(out, `x &lt; 0`) {
		t.Errorf("HTML characters inside math block should be escaped:\n%s", out)
	}
	if !strings.Contains(out, "<p>单行块公式后紧跟段落</p>") {
		t.Errorf("paragraph right after single-line math block was lost:\n%s", out)
	}
	if !strings.Contains(out, "<div class=\"math-block\">\\begin{aligned}\na &amp;= b \\\\\nc &amp;= d\n\\end{aligned}</div>") {
		t.Errorf("multi-line math block not rendered properly:\n%s", out)
	}
	if !strings.Contains(out, "<p>多行块公式后紧跟段落</p>") {
		t.Errorf("paragraph right after multi-line math block was lost:\n%s", out)
	}
}

func TestMathFencedCodeBlock(t *testing.T) {
	input := "```math\nI_{\\text{out}} = \\frac{a}{b}\n```\n"
	out := renderMarkdownForTest(t, input)

	if !strings.Contains(out, `<code class="language-math">I_{\text{out}} = \frac{a}{b}`) {
		t.Errorf("fenced math code block should preserve TeX:\n%s", out)
	}
}

func TestMathCurrencyAndCodeSpanNotMisparsed(t *testing.T) {
	cases := []struct {
		name     string
		input    string
		wantMath bool
		wantSub  string
	}{
		{
			name:     "currency range",
			input:    "价格在 $100-$200 之间",
			wantMath: false,
			wantSub:  "$100-$200",
		},
		{
			name:     "two prices in sentence",
			input:    "A 卖 $100 ，B 卖 $200 。",
			wantMath: false,
			wantSub:  "$100",
		},
		{
			name:     "price followed by real math",
			input:    "预算 $100，公式 $x + y$ 成立。",
			wantMath: true,
			wantSub:  `<span class="math-inline">x + y</span>`,
		},
		{
			name:     "inline code span",
			input:    "变量 `$HOME` 和 `$PATH` 不应解析",
			wantMath: false,
			wantSub:  `<code>$HOME</code>`,
		},
		{
			name:     "escaped dollar",
			input:    `字面量 \$x\$ 不是公式`,
			wantMath: false,
			wantSub:  "$x$",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := renderMarkdownForTest(t, tc.input)
			hasMath := strings.Contains(out, `class="math-inline"`) || strings.Contains(out, `class="math-block"`)
			if hasMath != tc.wantMath {
				t.Errorf("hasMath=%v, want %v\nout: %s", hasMath, tc.wantMath, out)
			}
			if !strings.Contains(out, tc.wantSub) {
				t.Errorf("expected %q in output:\n%s", tc.wantSub, out)
			}
		})
	}
}

func TestKatexAssetsServed(t *testing.T) {
	paths := []struct {
		url         string
		wantStatus  int
		wantTypePre string
	}{
		{"/-/katex/katex.min.js", http.StatusOK, "application/javascript"},
		{"/-/katex/katex.min.css", http.StatusOK, "text/css"},
		{"/-/katex/fonts/KaTeX_Main-Regular.woff2", http.StatusOK, "font/woff2"},
		{"/-/katex/fonts/missing.woff2", http.StatusNotFound, ""},
	}

	for _, tc := range paths {
		req := httptest.NewRequest(http.MethodGet, tc.url, nil)
		rec := httptest.NewRecorder()
		serveAsset(rec, req)
		if rec.Code != tc.wantStatus {
			t.Errorf("GET %s status=%d, want %d", tc.url, rec.Code, tc.wantStatus)
		}
		if tc.wantTypePre != "" && !strings.HasPrefix(rec.Header().Get("Content-Type"), tc.wantTypePre) {
			t.Errorf("GET %s Content-Type=%q, want prefix %q", tc.url, rec.Header().Get("Content-Type"), tc.wantTypePre)
		}
	}

	// 验证 katex.min.css 引用的所有字体均已内嵌且可正常访问
	re := regexp.MustCompile(`url\((fonts/[^)]+)\)`)
	matches := re.FindAllSubmatch(katexCSS, -1)
	if len(matches) == 0 {
		t.Fatal("no font urls found in katex.min.css")
	}
	for _, m := range matches {
		fontPath := "/-/katex/" + string(m[1])
		req := httptest.NewRequest(http.MethodGet, fontPath, nil)
		rec := httptest.NewRecorder()
		serveAsset(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("font referenced by katex.min.css not served: %s (status %d)", fontPath, rec.Code)
		}
	}
}
