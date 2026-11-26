package main

import (
	"bytes"
	"html"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	gmrenderer "github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var (
	kindMathBlock  = ast.NewNodeKind("MathBlock")
	kindMathInline = ast.NewNodeKind("MathInline")
)

type mathBlockNode struct {
	ast.BaseBlock
	lines  []string
	closed bool
}

func (n *mathBlockNode) Kind() ast.NodeKind { return kindMathBlock }

func (n *mathBlockNode) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, nil, nil)
}

func (n *mathBlockNode) rawTeX() string {
	return strings.TrimSpace(strings.Join(n.lines, "\n"))
}

type mathInlineNode struct {
	ast.BaseInline
	tex     string
	display bool
}

func (n *mathInlineNode) Kind() ast.NodeKind { return kindMathInline }

func (n *mathInlineNode) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, nil, nil)
}

// mathExtension 为 Goldmark 提供 $...$ 与 $$...$$ 数学公式解析，避免源码被 Markdown 与 Typographer 破坏。
type mathExtension struct{}

func newMathExtension() goldmark.Extender {
	return &mathExtension{}
}

func (e *mathExtension) Extend(m goldmark.Markdown) {
	m.Parser().AddOptions(
		parser.WithBlockParsers(util.Prioritized(&mathBlockParser{}, 690)),
		parser.WithInlineParsers(util.Prioritized(&mathInlineParser{}, 150)),
	)
	m.Renderer().AddOptions(
		gmrenderer.WithNodeRenderers(util.Prioritized(&mathHTMLRenderer{}, 500)),
	)
}

type mathBlockParser struct{}

func (p *mathBlockParser) Trigger() []byte {
	return []byte{'$'}
}

func consumeLine(reader text.Reader, line []byte, segment text.Segment) {
	n := segment.Len()
	if len(line) > 0 && line[len(line)-1] == '\n' {
		n--
	}
	if n > 0 {
		reader.Advance(n)
	}
}

func (p *mathBlockParser) Open(parent ast.Node, reader text.Reader, pc parser.Context) (ast.Node, parser.State) {
	line, segment := reader.PeekLine()
	indent, pos := util.IndentWidth(line, reader.LineOffset())
	if indent > 3 || pos+1 >= len(line) || line[pos] != '$' || line[pos+1] != '$' {
		return nil, parser.NoChildren
	}

	rest := trimLineEnding(line[pos+2:])
	trimmed := bytes.TrimRight(rest, " \t")

	node := &mathBlockNode{}
	if len(trimmed) >= 2 && bytes.HasSuffix(trimmed, []byte("$$")) && !isEscapedByte(trimmed, len(trimmed)-2) {
		body := strings.TrimSpace(string(trimmed[:len(trimmed)-2]))
		if body != "" {
			node.lines = append(node.lines, body)
		}
		node.closed = true
		consumeLine(reader, line, segment)
		return node, parser.NoChildren
	}

	if first := strings.TrimSpace(string(rest)); first != "" {
		node.lines = append(node.lines, first)
	}
	consumeLine(reader, line, segment)
	return node, parser.NoChildren
}

func (p *mathBlockParser) Continue(node ast.Node, reader text.Reader, pc parser.Context) parser.State {
	n := node.(*mathBlockNode)
	if n.closed {
		return parser.Close
	}

	line, segment := reader.PeekLine()
	raw := trimLineEnding(line)
	trimmed := bytes.TrimSpace(raw)

	if bytes.Equal(trimmed, []byte("$$")) {
		n.closed = true
		reader.Advance(segment.Len())
		return parser.Close
	}

	rightTrimmed := bytes.TrimRight(raw, " \t")
	if len(rightTrimmed) >= 2 && bytes.HasSuffix(rightTrimmed, []byte("$$")) && !isEscapedByte(rightTrimmed, len(rightTrimmed)-2) {
		if before := string(rightTrimmed[:len(rightTrimmed)-2]); strings.TrimSpace(before) != "" {
			n.lines = append(n.lines, before)
		}
		n.closed = true
		reader.Advance(segment.Len())
		return parser.Close
	}

	n.lines = append(n.lines, string(raw))
	consumeLine(reader, line, segment)
	return parser.Continue | parser.NoChildren
}

func (p *mathBlockParser) Close(node ast.Node, reader text.Reader, pc parser.Context) {}

func (p *mathBlockParser) CanInterruptParagraph() bool { return true }

func (p *mathBlockParser) CanAcceptIndentedLine() bool { return false }

type mathInlineParser struct{}

func (p *mathInlineParser) Trigger() []byte {
	return []byte{'$'}
}

func (p *mathInlineParser) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	line, _ := block.PeekLine()
	if len(line) < 2 || line[0] != '$' {
		return nil
	}

	if line[1] == '$' {
		return parseInlineDoubleDollar(block)
	}
	return parseInlineSingleDollar(block)
}

func parseInlineDoubleDollar(block text.Reader) ast.Node {
	lineNum, pos := block.Position()
	block.Advance(2)

	var buf bytes.Buffer
	for {
		line, _ := block.PeekLine()
		if line == nil {
			block.SetPosition(lineNum, pos)
			return nil
		}

		for i := 0; i < len(line); i++ {
			if line[i] == '$' && i+1 < len(line) && line[i+1] == '$' && !isEscapedByte(line, i) {
				buf.Write(line[:i])
				tex := strings.TrimSpace(buf.String())
				if tex == "" {
					block.SetPosition(lineNum, pos)
					return nil
				}
				block.Advance(i + 2)
				return &mathInlineNode{tex: tex, display: true}
			}
		}

		buf.Write(line)
		block.Advance(len(line))
	}
}

func parseInlineSingleDollar(block text.Reader) ast.Node {
	firstLine, _ := block.PeekLine()
	if len(firstLine) < 2 || isMathSpace(firstLine[1]) {
		return nil
	}

	lineNum, pos := block.Position()
	block.Advance(1)

	var buf bytes.Buffer
	for {
		line, _ := block.PeekLine()
		if line == nil {
			block.SetPosition(lineNum, pos)
			return nil
		}

		for i := 0; i < len(line); i++ {
			if line[i] != '$' || isEscapedByte(line, i) {
				continue
			}

			// 闭合 $ 前不能是空白，后不能紧跟另一个 $ 或数字（避免误伤 $100-$200 货币写法）
			hasContent := buf.Len() > 0 || i > 0
			var prev byte
			if i > 0 {
				prev = line[i-1]
			} else if buf.Len() > 0 {
				prev = buf.Bytes()[buf.Len()-1]
			}
			nextIsInvalid := i+1 < len(line) && (line[i+1] == '$' || (line[i+1] >= '0' && line[i+1] <= '9'))

			if !hasContent || isMathSpace(prev) || nextIsInvalid {
				block.SetPosition(lineNum, pos)
				return nil
			}

			buf.Write(line[:i])
			block.Advance(i + 1)
			return &mathInlineNode{tex: buf.String(), display: false}
		}

		buf.Write(line)
		block.Advance(len(line))
	}
}

func trimLineEnding(line []byte) []byte {
	line = bytes.TrimSuffix(line, []byte("\n"))
	line = bytes.TrimSuffix(line, []byte("\r"))
	return line
}

func isMathSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

func isEscapedByte(line []byte, idx int) bool {
	count := 0
	for i := idx - 1; i >= 0 && line[i] == '\\'; i-- {
		count++
	}
	return count%2 == 1
}

type mathHTMLRenderer struct{}

func (r *mathHTMLRenderer) RegisterFuncs(reg gmrenderer.NodeRendererFuncRegisterer) {
	reg.Register(kindMathBlock, r.renderBlock)
	reg.Register(kindMathInline, r.renderInline)
}

func (r *mathHTMLRenderer) renderBlock(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*mathBlockNode)
	_, _ = w.WriteString(`<div class="math-block">`)
	_, _ = w.WriteString(html.EscapeString(n.rawTeX()))
	_, _ = w.WriteString("</div>\n")
	return ast.WalkSkipChildren, nil
}

func (r *mathHTMLRenderer) renderInline(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*mathInlineNode)
	if n.display {
		_, _ = w.WriteString(`<span class="math-inline" data-math-display="true">`)
	} else {
		_, _ = w.WriteString(`<span class="math-inline">`)
	}
	_, _ = w.WriteString(html.EscapeString(n.tex))
	_, _ = w.WriteString("</span>")
	return ast.WalkSkipChildren, nil
}

const mathCSS = `
      .markdown-body .math-block {
        margin: 16px 0;
        padding: 4px 0;
        overflow-x: auto;
        overflow-y: hidden;
        max-width: 100%;
      }

      .markdown-body .math-block[hidden] {
        display: none;
      }

      .markdown-body .math-block > .katex-display {
        margin: 0.2em 0;
      }

      .markdown-body .math-inline .katex {
        font-size: 1.05em;
      }

      .markdown-body.is-exporting-image .math-block {
        overflow-x: visible;
      }
`

const mathScript = `<script>
  (function () {
    // 仅在页面含公式节点或 math 代码块时按需加载内嵌 KaTeX
    var CSS_URL = "/-/katex/katex.min.css?v=` + katexVersion + `";
    var JS_URL = "/-/katex/katex.min.js?v=` + katexVersion + `";

    var inlineAndBlock = Array.prototype.slice.call(
      document.querySelectorAll(".markdown-body .math-inline, .markdown-body .math-block")
    );
    var fenced = Array.prototype.slice.call(
      document.querySelectorAll(".markdown-body pre > code.language-math")
    );
    if (!inlineAndBlock.length && !fenced.length) return;

    function loadStylesheet(href) {
      return new Promise(function (resolve, reject) {
        var link = document.createElement("link");
        link.rel = "stylesheet";
        link.href = href;
        link.addEventListener("load", resolve, { once: true });
        link.addEventListener("error", function () {
          reject(new Error("内嵌 KaTeX 样式加载失败: " + href));
        }, { once: true });
        document.head.appendChild(link);
      });
    }

    function loadScript(src) {
      return new Promise(function (resolve, reject) {
        var script = document.createElement("script");
        script.async = true;
        script.src = src;
        script.addEventListener("load", function () {
          resolve(window.katex);
        }, { once: true });
        script.addEventListener("error", function () {
          reject(new Error("内嵌 KaTeX 脚本加载失败: " + src));
        }, { once: true });
        document.head.appendChild(script);
      });
    }

    function renderAll(katex) {
      inlineAndBlock.forEach(function (el) {
        var tex = el.textContent;
        var displayMode =
          el.classList.contains("math-block") || el.dataset.mathDisplay === "true";
        katex.render(tex, el, {
          displayMode: displayMode,
          throwOnError: false,
          strict: "ignore",
        });
      });

      fenced.forEach(function (code) {
        var pre = code.parentElement;
        var holder = document.createElement("div");
        holder.className = "math-block";
        pre.parentNode.insertBefore(holder, pre);
        katex.render(code.textContent.trim(), holder, {
          displayMode: true,
          throwOnError: false,
          strict: "ignore",
        });
        pre.hidden = true;
      });
    }

    window.markdirMathReady = Promise.all([loadStylesheet(CSS_URL), loadScript(JS_URL)])
      .then(function (results) {
        var katex = results[1];
        if (!katex) throw new Error("KaTeX 初始化失败");
        renderAll(katex);
      })
      .catch(function (error) {
        console.error("katex unavailable, keeping raw math:", error);
      });
  })();
</script>`
