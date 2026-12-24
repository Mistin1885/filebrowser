"""Build the startup icon font from the bundled Material Symbols font."""
import json
import sys

from fontTools import subset
from fontTools.ttLib import TTFont
from fontTools.ttLib.tables._g_l_y_f import Glyph
from fontTools.varLib.instancer import instantiateVariableFont


def ligatures(font):
    chars = {glyph: chr(code) for code, glyph in font.getBestCmap().items() if code < 128}
    names = {}
    for lookup in font["GSUB"].table.LookupList.Lookup:
        for table in lookup.SubTable:
            table = getattr(table, "ExtSubTable", table)
            for first, substitutions in getattr(table, "ligatures", {}).items():
                for substitution in substitutions:
                    parts = [first, *substitution.Component]
                    if all(part in chars for part in parts):
                        names["".join(chars[part] for part in parts)] = substitution.LigGlyph
    return names


def build(source, output, names):
    glyphs = ligatures(source)
    font = instantiateVariableFont(source, {"FILL": 1, "GRAD": 0, "opsz": 24, "wght": 400})
    icon_glyphs = {glyphs[name] for name in names}
    selected = set(icon_glyphs)
    # The source uses single substitutions for alternate filled glyphs.
    # Retain these targets without adding every ligature that uses ASCII.
    for lookup in font["GSUB"].table.LookupList.Lookup:
        for table in lookup.SubTable:
            selected.update(target for glyph, target in getattr(table, "mapping", {}).items() if glyph in icon_glyphs)
    options = subset.Options()
    options.layout_features = ["rlig", "rclt", "liga"]
    options.layout_closure = False
    subsetter = subset.Subsetter(options=options)
    subsetter.populate(glyphs=selected, unicodes=range(32, 127))
    subsetter.subset(font)
    # Keep ASCII as shaping input only. An absent ligature must not become
    # visible letters or acquire a multi-character width in the startup font.
    for code, glyph in font.getBestCmap().items():
        if 32 <= code < 127 and glyph not in icon_glyphs:
            font["glyf"][glyph] = Glyph()
            font["hmtx"].metrics[glyph] = (0, 0)
    missing = set(names) - ligatures(font).keys()
    if missing:
        raise RuntimeError(f"Missing glyphs in generated subset: {', '.join(sorted(missing))}")
    font.flavor = "woff2"
    font.recalcTimestamp = False
    font.save(output)


if __name__ == "__main__":
    source, *output = sys.argv[1:]
    with TTFont(source) as font:
        if output:
            build(font, output[0], json.load(sys.stdin))
        else:
            print(json.dumps(sorted(ligatures(font))))
