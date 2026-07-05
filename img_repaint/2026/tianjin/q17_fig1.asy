// Source PDF: source/普通高考/2026/2026天津.pdf
// Page: 3
// PDF embedded bitmap attempt: succeeded; extracted complete figure at tmp/pdf_extract/2026_tianjin/2026_tianjin-003.png
// Grid evidence: tmp/redraw_grid/2026_tianjin/page-3-grid100.png, tmp/redraw_grid/2026_tianjin/page-3-grid50.png
// Page crop evidence: tmp/redraw_crops/2026_tianjin/q17_orig_v2.png; coarse page crop box x1=60,y1=130,x2=270,y2=340 on the no-grid page
// Elements: cuboid ABCD-A1B1C1D1; marked points E on A1D1 and F on C1C; hidden diagonals and back edges.
// Relations: AB=2, AD=4, AA1=3; A1E:ED1=3:1; C1F:FC=1:2; A, B, C, D and A1, B1, C1, D1 are cuboid vertices; E and F lie on their respective edges.
// solid segments: A--B, B--C, C--C1, C1--D1, D1--A1, A1--B1, B1--C1, A--A1, B--B1
// dashed segments: A--D, D--C, D--D1, A--E, E--C, E--F
// View semantics: a hand-tuned 2D line drawing that matches the source bitmap's
// upright front face, right-receding depth, and visible/hidden-edge ordering.
// Label avoidance: keep E near the upper left back edge and F on the right edge,
// with labels offset away from dashed diagonals and the top front edge.

import three;

size(13.8cm, 15.1cm);
currentprojection = orthographic(0, 0, 1, up=Z, center=true);
defaultpen(linewidth(0.9bp));

triple guard = (0, 0, 0);
pen s = linewidth(1.0bp);
pen h = dashed + linewidth(1.0bp);
pen lp = fontsize(7pt);

// Front / back face vertices in screen coordinates.
draw((0.55, 0.10)--(4.00, 0.10), s);          // A--B
draw((4.00, 0.10)--(5.05, 1.20), s);          // B--C
draw((5.05, 1.20)--(5.05, 5.25), s);          // C--C1
draw((5.05, 5.25)--(3.35, 5.25), s);          // C1--D1
draw((3.35, 5.25)--(0.55, 4.35), s);          // D1--A1
draw((0.55, 4.35)--(3.70, 4.35), s);          // A1--B1
draw((3.70, 4.35)--(5.05, 5.25), s);          // B1--C1
draw((0.55, 0.10)--(0.55, 4.35), s);          // A--A1
draw((3.70, 0.10)--(3.70, 4.35), s);          // B--B1

draw((0.55, 0.10)--(2.00, 1.20), h);          // A--D
draw((2.00, 1.20)--(5.05, 1.20), h);          // D--C
draw((2.00, 1.20)--(2.00, 5.25), h);          // D--D1
draw((0.55, 0.10)--(1.30, 4.65), h);          // A--E
draw((1.30, 4.65)--(5.05, 1.20), h);          // E--C
draw((1.30, 4.65)--(5.05, 3.65), h);          // E--F

label("$A$", (0.55, 0.10), SW, lp);
label("$B$", (3.70, 0.10), S, lp);
label("$C$", (5.05, 1.20), E, lp);
label("$D$", (2.00, 1.20), S, lp);
label("$A_1$", (0.55, 4.35), W, lp);
label("$B_1$", (3.70, 4.35), SE, lp);
label("$C_1$", (5.05, 5.25), NE, lp);
label("$D_1$", (2.00, 5.25), N, lp);
label("$E$", (1.30, 4.65), NW, lp);
label("$F$", (5.05, 3.65), E, lp);
