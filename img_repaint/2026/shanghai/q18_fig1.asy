// Source: source/普通高考/2026/2026上海.pdf
// Page: 3
// Crop evidence: tmp/redraw_crops/2026/shanghai_q18_orig.png
// Grid evidence: tmp/redraw_grid/2026/shanghai_p3_grid100.jpg and tmp/redraw_grid/2026/shanghai_p3_grid50.jpg
// Crop box on no-grid page: x1=830, y1=315, x2=1125, y2=515, pad=8
// Elements: pyramid P-ABCD, rectangular base ABCD, foot H of PH on AD, points A,B,C,D,H,P, hidden diagonals/auxiliary lines.
// Relations: AB=2, AH=1, HD=4, so AD=5; PH ⟂ plane ABCD; H lies on AD; visible edges are PA, PB, PC, PD, AB, BC, CD; dashed lines are AD, AH, HD, BH, HC, PH.
// Visible / hidden / dashed segments:
//   solid: P--A, P--B, P--C, P--D, A--B, B--C, C--D
//   dashed: A--D, A--H, H--D, B--H, H--C, P--H
// Label avoidance: place labels outside the pyramid body or above/below their vertices so they do not collide with edges or dashed auxiliaries.
// View semantics: a front-left elevated perspective that keeps AD as the back edge, BC as the front edge, and H between A and D, matching the printed figure.

import three;

size(6.1cm);
defaultpen(linewidth(0.8bp));
currentprojection = perspective(7, 4, 3);

triple A = (0, 0, 0);
triple D = (5, 0, 0);
triple B = (0, 2, 0);
triple C = (5, 2, 0);
triple H = (1, 0, 0);
triple P = (1, 0, sqrt(5));

draw(P--A);
draw(P--B);
draw(P--C);
draw(P--D);
draw(A--B);
draw(B--C);
draw(C--D);

draw(A--D, dashed);
draw(A--H, dashed);
draw(H--D, dashed);
draw(B--H, dashed);
draw(H--C, dashed);
draw(P--H, dashed);

label("$P$", P, N);
label("$A$", A, NW);
label("$B$", B, SW);
label("$C$", C, SE);
label("$D$", D, E);
label("$H$", H, S);
