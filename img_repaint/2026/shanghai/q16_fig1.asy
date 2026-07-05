import three;

// Source: 2026 Shanghai Q16 solution.
// A is the origin; AB, AD, AA1 are the coordinate axes used in the solution.
// Hidden edges in this view: A-B, A-D, A-A1.

currentprojection = orthographic(5,4,2,center=true);
size3(4.2cm,4.8cm,5.2cm);
pen p = linewidth(0.8);
pen q = dashed+linewidth(0.8);

triple A=(0,0,0), B=(1,0,0), C=(1,1,0), D=(0,1,0);
triple A1=(0,0,1), B1=(1,0,1), C1=(1,1,1), D1=(0,1,1);

draw(A--B, q);
draw(B--C, p);
draw(C--D, p);
draw(D--A, q);

draw(A--A1, q);
draw(B--B1, p);
draw(C--C1, p);
draw(D--D1, p);

draw(A1--B1, p);
draw(B1--C1, p);
draw(C1--D1, p);
draw(D1--A1, p);

// Axes at A, matching the problem statement.
draw(A--(A+1.25*X), Arrow3(6));
draw(A--(A+1.25*Y), Arrow3(6));
draw(A--(A+1.15*Z), Arrow3(6));

label("$A$", A, SW);
label("$B$", B, SW);
label("$C$", C, SE);
label("$D$", D, E);
label("$A_1$", A1, NW);
label("$B_1$", B1, W);
label("$C_1$", C1, E);
label("$D_1$", D1, NE);
label("$x$", A+1.33*X, SW);
label("$y$", A+1.33*Y, E);
label("$z$", A+1.23*Z, N);
