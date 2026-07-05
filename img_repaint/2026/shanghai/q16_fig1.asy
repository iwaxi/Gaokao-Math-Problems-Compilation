// Source: source/普通高考/2026/2026上海.pdf
// Page: 2
// Crop evidence: tmp/redraw_crops/2026/shanghai_q16_orig.png
// Grid evidence: tmp/redraw_grid/2026/shanghai_p2_grid100.jpg and tmp/redraw_grid/2026/shanghai_p2_grid50.jpg
// Crop box on no-grid page: x1=885, y1=386, x2=1095, y2=625, pad=8
// Elements: cube vertices A,B,C,D,A1,B1,C1,D1; coordinate axes x,y,z; hidden edges AD and AA1.
// Relations: A is origin; AB || x-axis; AD || y-axis; AA1 || z-axis; B,C,D and B1,C1,D1 form visible/hidden cube edges; no AC1 segment is drawn in the source figure.
// Visible / hidden / dashed segments:
//   solid: A--B, B--C, C--D, B--B1, C--C1, D--D1, A1--B1, B1--C1, C1--D1, A1--D1
//   dashed: A--D, A--A1
//   arrows: x, y, z axes extend beyond B, D, A1 respectively
// Label avoidance: use outward label directions so labels do not sit on edges, arrowheads, or the dashed axis lines.
// View semantics: a slightly elevated front-left perspective, with x slanting down-left, y to the right, and z upward, matching the printed cube orientation.

import three;

size(5.2cm);
defaultpen(linewidth(0.8bp));
currentprojection = perspective(6, 4, 3);

triple A = (0, 0, 0);
triple B = (1, 0, 0);
triple D = (0, 1, 0);
triple C = B + D;
triple A1 = (0, 0, 1);
triple B1 = B + A1;
triple C1 = C + A1;
triple D1 = D + A1;

draw(A--1.30*B, arrow=Arrow3);
draw(A--1.22*D, arrow=Arrow3);
draw(A--1.20*A1, arrow=Arrow3);

draw(A--B);
draw(B--C);
draw(C--D);
draw(B--B1);
draw(C--C1);
draw(D--D1);
draw(A1--B1);
draw(B1--C1);
draw(C1--D1);
draw(A1--D1);

draw(A--D, dashed);
draw(A--A1, dashed);

label("$x$", 1.34*B, SW);
label("$y$", 1.27*D, E);
label("$z$", 1.23*A1, N);

label("$A$", A, SW);
label("$B$", B, SW);
label("$C$", C, SE);
label("$D$", D, E);
label("$A_1$", A1, NW);
label("$B_1$", B1, NW);
label("$C_1$", C1, NE);
label("$D_1$", D1, NE);
