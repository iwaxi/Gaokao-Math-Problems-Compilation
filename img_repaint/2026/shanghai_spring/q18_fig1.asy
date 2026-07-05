import three;

size(7.8cm);
currentprojection = perspective(camera=(10,-12,7), target=(2,2,1.3), up=Z, zoom=1.05);

pen thickpen = linewidth(1.1);
pen dashpen = linewidth(0.95) + dashed;

// 题干与解析给出的空间坐标。
triple A = (0,0,0);
triple B = (4,0,0);
triple C = (4,4,0);
triple D = (0,4,0);
triple A1 = (1,1,3);
triple B1 = (3,1,3);
triple C1 = (3,3,3);
triple D1 = (1,3,3);
triple H = (2,2,0);

// 外框与上底。
draw(A--B--C--D--cycle, thickpen);
draw(A1--B1--C1--D1--cycle, thickpen);
draw(A--A1, thickpen);
draw(B--B1, thickpen);
draw(C--C1, thickpen);

// 题图中的辅助虚线。
draw(A--H--D, dashpen);
draw(B--H--A1, dashpen);
draw(A1--H, dashpen);
draw(D--D1, dashpen);

label("$A$", A, SW);
label("$B$", B, S);
label("$C$", C, E);
label("$D$", D, W);
label("$A_1$", A1, W);
label("$B_1$", B1, N);
label("$C_1$", C1, N);
label("$D_1$", D1, NW);
label("$H$", H, N);
