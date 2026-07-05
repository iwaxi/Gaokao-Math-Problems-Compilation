import three;

// Source: 2026 Shanghai Q18 statement and solution.
// Base rectangle data from AH=1, HD=4, AB=2:
// A=(0,0,0), B=(2,0,0), D=(0,5,0), C=(2,5,0), H=(0,1,0).
// P is directly above H; its height is schematic and only for visual balance.

currentprojection = perspective(5,4,2);
size3(4.6cm,4.4cm,5.2cm);
pen p = linewidth(0.8);
pen q = dashed+linewidth(0.8);

triple A=(0,0,0), B=(2.6,0,0), C=(2.6,6,0), D=(0,6,0), H=(0,1.2,0), P=(0,1.2,4.5);

// Base rectangle.
draw(A--B, q);
draw(B--C, p);
draw(C--D, p);
draw(D--A, q);

// Auxiliary segments shown in the original figure.
draw(B--H, q);
draw(H--C, q);
draw(P--H, q);

// Pyramid edges.
draw(P--B, p);
draw(P--C, p);
draw(P--D, p);

label("$P$", P, N);
label("$A$", A, NW);
label("$H$", H, N);
label("$B$", B, SW);
label("$C$", C, SE);
label("$D$", D, E);
