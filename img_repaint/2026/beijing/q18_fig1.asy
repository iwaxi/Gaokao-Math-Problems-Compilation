import three;

// 题干与解析给出的空间坐标：
// A(0,0,0), B(2,0,0), C(0,2,0), A_1(0,0,sqrt(2)),
// B_1(2,0,sqrt(2)), C_1(0,2,sqrt(2)).
// D 是 AC 的中点，E 是 A_1B_1 的中点，P=(1/2,1/2,sqrt(2))，且 EP // B_1C_1。
currentprojection = orthographic(5,4,2,center=true);
size3(5.0cm,4.8cm,5.0cm);

pen s = linewidth(0.9);
pen h = dashed + linewidth(0.9);

triple A  = (0, 0, 0);
triple B  = (2, 0, 0);
triple C  = (0, 2, 0);
triple A1 = (0, 0, sqrt(2));
triple B1 = (2, 0, sqrt(2));
triple C1 = (0, 2, sqrt(2));
triple D  = (0, 1, 0);
triple E  = (1, 0, sqrt(2));
triple P  = (0.5, 0.5, sqrt(2));

draw(B--C, s);
draw(B--B1, s);
draw(C--C1, s);
draw(A1--B1, s);
draw(A1--C1, s);
draw(B1--C1, s);

draw(A--B, h);
draw(A--C, h);
draw(A--A1, h);

draw(E--P, s);
draw(E--D, h);
draw(P--D, h);

label("$A$", A, SW);
label("$B$", B, SW);
label("$C$", C, SE);
label("$A_1$", A1, N);
label("$B_1$", B1, W);
label("$C_1$", C1, E);
label("$D$", D, S);
label("$E$", E, NW);
label("$P$", P, NE);
