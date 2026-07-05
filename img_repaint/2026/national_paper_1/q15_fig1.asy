// Source PDF: source/普通高考/2026/2026全国1(山东,广东,湖南,湖北,河北,江苏,福建,浙江,河南,江西,安徽).pdf
// Page: 2
// PDF embedded bitmap: tmp/redraw_2026_full_rework/pdfimages_extract/page2-000.png (attempted first and used for comparison original)
// Crop evidence: tmp/redraw_2026_full_rework/gs_page-2_grid100.png and tmp/redraw_2026_full_rework/gs_page-2_grid50.png
// Crop box on no-grid page: x1=70, y1=1160, x2=365, y2=1510, pad=0
// Elements: right triangular prism ABC-A_1B_1C_1; midpoint D of AB; midpoint E of AC_1; labels A,B,C,A_1,B_1,C_1,D,E; visible and hidden edges.
// Relations: A,B,C are the base vertices with \angle ACB=90^\circ and AC=BC; A_1,B_1,C_1 are vertically above A,B,C respectively; D is the midpoint of AB; E is the midpoint of AC_1.
// Visible / hidden / dashed segments:
//   solid: A--B, A--A_1, B--B_1, A_1--B_1, A_1--C_1, B_1--C_1
//   dashed: A--C, B--C, C--C_1, A--C_1, E--D
// Label avoidance: place A and B just outside the bottom corners, A_1 and B_1 outside the top corners, C_1 above the apex, C slightly below-right of the hidden vertex, and E left of the dashed diagonal so labels do not sit on hidden edges.
// View semantics: a front-left elevated axonometric view of a right triangular prism, with the front face A A_1 B_1 B rectangular, the hidden base vertex C centered behind the front edge, and the top apex C_1 directly above C.

import three;

size(6.0cm);
defaultpen(linewidth(0.8bp));
currentprojection = orthographic(0, 1, 0, up=Z, center=true);

triple A  = (29, 0, 298);
triple B  = (266, 0, 298);
triple C  = (191, 0, 206);
triple A1 = (29, 0, 133);
triple B1 = (266, 0, 133);
triple C1 = (191, 0, 51);
triple D  = (145, 0, 298);
triple E  = (111, 0, 158);

draw(A--C, dashed);
draw(B--C, dashed);
draw(C--C1, dashed);
draw(A--C1, dashed);
draw(E--D, dashed);

draw(A--B);
draw(A--A1);
draw(B--B1);
draw(A1--B1);
draw(A1--C1);
draw(B1--C1);

label("$C_1$", C1, N);
label("$A_1$", A1, W);
label("$B_1$", B1, E);
label("$E$", E, W);
label("$C$", C, SE);
label("$A$", A, SW);
label("$D$", D, S);
label("$B$", B, SE);
