import three;

// Source: 2026 national paper 1, Q15.
// Prism vertices: A,B,C on the base; A1,B1,C1 are the vertical translates.
// D is the midpoint of AB; E is the midpoint of AC1.
// Hidden lines in this view: A--C, A--C1, C--B, C--C1, and E--D is inside the solid.

currentprojection = orthographic((0,1,0), up=Z, target=O, center=true);
size3(6.2cm,5.0cm,5.8cm);
pen s = linewidth(0.9);
pen h = dashed + linewidth(0.9);

triple A  = (0.0,0.0,0.0);
triple B  = (3.8,0.0,0.0);
triple C  = (1.9,1.05,0.0);
triple A1 = (0.0,0.0,2.0);
triple B1 = (3.8,0.0,2.0);
triple C1 = (1.9,1.05,2.0);
triple D  = (1.9,0.0,0.0);
triple E  = (0.95,0.525,1.0);

// Outer prism.
draw(A--A1, s);
draw(B--B1, s);
draw(A1--B1, s);
draw(A1--C1, s);
draw(C1--B1, s);

// Base and hidden edges.
draw(A--B, s);
draw(A--C, h);
draw(C--B, h);
draw(A--C1, h);
draw(C--C1, h);

// Interior segments from the statement.
draw(E--D, h);

label("$A$", A, SE);
label("$B$", B, SW);
label("$C$", C, N);
label("$A_1$", A1, E);
label("$B_1$", B1, W);
label("$C_1$", C1, N);
label("$D$", D, S);
label("$E$", E, NW);
