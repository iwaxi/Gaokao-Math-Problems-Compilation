size(6.2cm);
currentpen = linewidth(0.9);
pen hidden = dashed + linewidth(0.9);

// Source: 2026 national paper 1, Q15.
// Keep the prism topology, D as midpoint of AB, and E as midpoint of AC_1.
pair A  = (0.0,0.0);
pair B  = (4.2,0.0);
pair C  = (2.35,1.45);
pair A1 = (0.0,2.7);
pair B1 = (4.2,2.7);
pair C1 = (2.35,4.05);
pair D  = (2.1,0.0);
pair E  = interp(A,C1,0.5);

draw(A--B);
draw(A--A1);
draw(B--B1);
draw(A1--B1);
draw(A1--C1);
draw(C1--B1);

draw(A--C, hidden);
draw(C--B, hidden);
draw(C--C1, hidden);
draw(A--C1, hidden);
draw(E--D, hidden);

label("$A$", A, SW);
label("$B$", B, SE);
label("$C$", C, E);
label("$A_1$", A1, W);
label("$B_1$", B1, E);
label("$C_1$", C1, N);
label("$D$", D, S);
label("$E$", E, NW);
