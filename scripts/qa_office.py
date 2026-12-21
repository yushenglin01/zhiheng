"""Independent Office readers for the synthetic weekly report created by make browser."""
import io
import subprocess
import sys
import xml.etree.ElementTree as ET
from zipfile import ZipFile

from acceptance import Client, MODE, passed
from qa import project, settings


def word(body, title):
    with ZipFile(io.BytesIO(body)) as archive:
        xml = ET.fromstring(archive.read("word/document.xml"))
        content = "".join(xml.itertext())
    reader = "Open XML"
    if sys.platform == "darwin":
        content = subprocess.check_output(
            ["/usr/bin/textutil", "-format", "docx", "-convert", "txt", "-stdin", "-stdout"], input=body
        ).decode()
        reader = "textutil"
    assert title in content and "全部部门" in content and "游戏投放指标口径" in content
    passed("Word 标题、范围与引用", reader=reader)


def spreadsheet(body, result):
    from openpyxl import load_workbook

    book = load_workbook(io.BytesIO(body))
    table = book.worksheets[1]
    assert len(result["rows"]) == 5
    assert table.max_row == 2 + len(result["rows"])
    assert table.max_column == 1 + len(result["metrics"])
    for j, row in enumerate([result["total"], *result["rows"]], 2):
        if j > 2:
            assert table.cell(j, 1).value == row[result["plan"]["group"]]
        for i, metric in enumerate(result["metrics"], 2):
            cell = table.cell(j, i)
            assert cell.value == row[metric["key"]] and cell.data_type == "n"
    assert all(cell.data_type != "f" for sheet in book for row in sheet for cell in row)
    book.close()
    passed("Excel 渠道、合计与数值类型，跨工作表检查无公式", groups=len(result["rows"]))


def slides(body, title, result):
    from pptx import Presentation

    deck = Presentation(io.BytesIO(body))
    texts = []
    for slide in deck.slides:
        for shape in slide.shapes:
            assert shape.left >= 0 and shape.top >= 0
            assert shape.left + shape.width <= deck.slide_width
            assert shape.top + shape.height <= deck.slide_height
            if shape.has_text_frame:
                texts.append(shape.text)
    assert title in texts and "全部部门" in "".join(texts) and "游戏投放指标口径" in "".join(texts)
    assert f'{result["total"][result["metrics"][0]["key"]]:.2f}' in texts
    assert len(deck.slides) >= 3 and len(deck.slide_masters) == len(deck.slide_layouts) == 1
    clone = io.BytesIO()
    deck.save(clone)
    clone.seek(0)
    assert len(Presentation(clone).slides) == len(deck.slides)
    passed("PowerPoint 可编辑文字、指标、页面边界和另存回读", slides=len(deck.slides), shapes=len(texts))


def main():
    if MODE != "amd64" or not project(MODE).startswith("zhiheng-qa-"):
        raise SystemExit("Use the isolated amd64 QA project")
    cfg = settings(MODE)
    assert cfg["ZH_MODE"] == "demo" and cfg["ZH_PORT"] == "8714"
    user = Client()
    assert user.port == 8714 and user.call("/info")["demo"]
    user.login()
    row = next(
        (r for r in user.call("/ai/flow-runs") if r["state"] == "succeeded" and r["title"].startswith("渠道周报")),
        None,
    )
    if row is None:
        raise SystemExit("Run make browser first to create the synthetic weekly report.")
    path = f"/ai/flow-runs/{row['id']}"
    result = user.call(path)["results"]["data"]["answer"]["result"]
    word(user.call(path + "/export?format=docx", raw=True), row["title"])
    spreadsheet(user.call(path + "/export?format=xlsx", raw=True), result)
    slides(user.call(path + "/export?format=pptx", raw=True), row["title"], result)


if __name__ == "__main__":
    main()
