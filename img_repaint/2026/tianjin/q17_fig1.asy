import three;

size3(5.2cm,4.6cm,4.2cm);
currentprojection = perspective(4,3,2);
pen solid = linewidth(0.8);
pen hidden = dashed + linewidth(0.8);

// 坐标建模：A=(0,0,0), B=(2,0,0), D=(0,4,0), A1=(0,0,3).
// E 在 A1D1 上且 A1E = 3 ED1, 所以 E = (0,1,3).
// F 在 C1C 上且 2 C1F = FC, 所以 F = (2,4,2).
triple A=(0,0,0), B=(2,0,0), D=(0,4,0), C=(2,4,0);
triple A1=(0,0,3), B1=(2,0,3), D1=(0,4,3), C1=(2,4,3);
triple E=interp(A1,D1,0.75);
triple F=interp(C1,C,1/3);

// 可见外框。
draw(A--B--B1--A1--cycle, solid);
draw(B--C--C1--B1, solid);
draw(A1--D1--C1, solid);

// 隐边与题设辅助线。
draw(A--D, hidden);
draw(D--C, hidden);
draw(D--D1, hidden);
draw(A--E, hidden);
draw(E--F, hidden);
draw(E--C, hidden);
draw(D--F, hidden);

label("$A$", A, SW);
label("$B$", B, S);
label("$C$", C, SE);
label("$D$", D, S);
label("$A_1$", A1, W);
label("$B_1$", B1, E);
label("$C_1$", C1, NE);
label("$D_1$", D1, N);
label("$E$", E, NW);
label("$F$", F, E);
