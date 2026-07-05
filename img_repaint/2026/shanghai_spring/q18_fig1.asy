// original_pdf: source/春季高考/2026/2026上海春季.pdf
// page: 3
// evidence: tmp/pages/shanghai_spring_p03.png rendered from the original PDF; tmp/crop_grid/shanghai_spring_p03_grid100.png as the 100px grid check; final original-side comparison crop box on the no-grid page image is x1=55, y1=705, x2=455, y2=985
// elements: frustum ABCD-A1B1C1D1; vertices A,B,C,D,A1,B1,C1,D1; visible edges AB, BC, A1B1, B1C1, C1D1, D1A1, AA1, BB1, CC1; hidden edges AD, CD, DD1
// relations: the base is square ABCD with AB=4; the top is the parallel square A1B1C1D1 with A1B1=2; D and D1 are the back-left vertices; dashed edges are the hidden back-left, back-bottom, and back vertical edges
// solid segments: A--B, B--C, A--A1, B--B1, C--C1, A1--B1, B1--C1, C1--D1, D1--A1
// dashed segments: A--D, D--C, D--D1
// labels: keep A and B below the front edge, C to the right, D slightly inside-left of the dashed back edge, and offset the top labels from the top edges so they remain readable
// view semantics: a front-left elevated perspective that keeps the front face A-B-B1-A1 readable, makes D and D1 the hidden back-left vertices, and keeps the top square smaller than the base while preserving parallelism

import three;

size(6.2cm);
defaultpen(linewidth(0.8bp));
currentprojection = perspective(7, 4, 3);

triple A = (0, 4, 0);
triple B = (4, 4, 0);
triple C = (4, 0, 0);
triple D = (0, 0, 0);
triple A1 = (1, 3, 3);
triple B1 = (3, 3, 3);
triple C1 = (3, 1, 3);
triple D1 = (1, 1, 3);

draw(A--B);
draw(B--C);
draw(A--A1);
draw(B--B1);
draw(C--C1);
draw(A1--B1);
draw(B1--C1);
draw(C1--D1);
draw(D1--A1);

draw(A--D, dashed);
draw(D--C, dashed);
draw(D--D1, dashed);

label("$A$", C, SW);
label("$B$", (B + C) / 2, S);
label("$C$", A + (0.35, -0.02, 0), E);
label("$D$", D + (0.18, 0.10, 0), NW);
label("$A_1$", C1, NW);
label("$B_1$", B1, NE);
label("$C_1$", A1 + (0.12, 0.10, 0), NE);
label("$D_1$", D1, NW);
