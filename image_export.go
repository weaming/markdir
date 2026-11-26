package main

const imageExportHead = `<script src="/-/html-to-image.js?v=` + htmlToImageVersion + `"></script>`

const imageExportCSS = `
      .image-export {
        position: fixed;
        top: 14px;
        right: 60px;
        z-index: 100;
        min-height: 36px;
        padding: 0 12px;
        color: var(--fg);
        background: var(--card-bg);
        border: 1px solid var(--btn-border);
        border-radius: 6px;
        cursor: pointer;
        box-shadow: var(--card-shadow);
      }

      .image-export:hover {
        border-color: var(--link);
      }

      .image-export:focus-visible {
        outline: 2px solid var(--link);
        outline-offset: 2px;
      }

      .image-export:disabled {
        cursor: wait;
        opacity: 0.7;
      }

      @media (max-width: 600px) {
        .image-export {
          top: 10px;
          right: 54px;
          min-height: 34px;
          padding: 0 10px;
          font-size: 13px;
        }
      }
`

const imageExportButton = `<button id="image-export" class="image-export" type="button">下载 PNG</button>`

const imageExportScript = `<script>
      (function () {
        var button = document.getElementById("image-export");
        var target = document.querySelector(".markdown-body");
        if (!button || !target) return;

        function waitForImages() {
          var images = Array.prototype.slice.call(target.querySelectorAll("img"));
          return Promise.all(images.map(function (image) {
            if (image.complete) return Promise.resolve();
            return new Promise(function (resolve) {
              image.addEventListener("load", resolve, { once: true });
              image.addEventListener("error", resolve, { once: true });
            });
          }));
        }

        function fileName() {
          var path = decodeURIComponent(window.location.pathname);
          var name = path.split("/").pop() || "markdown";
          return name.replace(/\.md$/i, "") + ".png";
        }

        // 等待 mermaid 与数学公式渲染完成，否则截图里会缺少图表或公式
        function waitForDiagrams() {
          return window.markdirMermaidReady || Promise.resolve();
        }

        function waitForMath() {
          return window.markdirMathReady || Promise.resolve();
        }

        // 导出前将超出正文宽度的块级公式等比缩小，避免 PNG 中被裁切
        function fitWideMathBlocks() {
          var restore = [];
          var blocks = target.querySelectorAll(".math-block");
          blocks.forEach(function (block) {
            var inner = block.querySelector(".katex-display > .katex");
            if (!inner) return;
            var available = block.clientWidth;
            var actual = inner.scrollWidth;
            if (available > 0 && actual > available) {
              var prevSize = inner.style.fontSize;
              var ratio = available / actual;
              inner.style.fontSize = (ratio * 100).toFixed(2) + "%";
              restore.push(function () {
                inner.style.fontSize = prevSize;
              });
            }
          });
          return function () {
            restore.forEach(function (fn) { fn(); });
          };
        }

        async function exportImage() {
          if (!window.htmlToImage) {
            throw new Error("PNG 导出组件加载失败，请检查网络连接");
          }
          await Promise.all([waitForImages(), waitForDiagrams(), waitForMath()]);
          await document.fonts.ready;
          target.classList.add("is-exporting-image");
          var restoreMath = fitWideMathBlocks();
          var dataUrl;
          try {
            dataUrl = await window.htmlToImage.toPng(target, {
              cacheBust: true,
              pixelRatio: 2,
              skipAutoScale: true,
              style: { margin: "0" },
            });
          } finally {
            restoreMath();
            target.classList.remove("is-exporting-image");
          }
          var link = document.createElement("a");
          link.download = fileName();
          link.href = dataUrl;
          link.click();
        }

        button.addEventListener("click", async function () {
          button.disabled = true;
          button.textContent = "生成中…";
          try {
            await exportImage();
          } catch (error) {
            console.error("PNG export failed:", error);
            window.alert(error.message || "PNG 导出失败，请稍后重试");
          } finally {
            button.disabled = false;
            button.textContent = "下载 PNG";
          }
        });
      })();
    </script>`
