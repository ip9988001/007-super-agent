# cap-ops-pandoc

## 一句话
Convert documents between Markdown, HTML, DOCX, and LaTeX using pandoc.

## 何时用
转换 Markdown、HTML、DOCX、LaTeX 等文档格式

## 怎么调
```
pandoc in.md -o out.html                    # md → html
pandoc in.md -o out.docx                    # md → Word（需要 docx 模板时加 --reference-doc）
pandoc in.html -t markdown -o out.md        # html → md（抓来的页面转纯文本常用）
pandoc in.md -o out.pdf --pdf-engine=xelatex # 出 PDF 要 latex 引擎（本机未验证有）
pandoc -s --toc in.md -o out.html           # 独立文件 + 目录
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
