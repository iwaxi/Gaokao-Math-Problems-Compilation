import three;

size(6.0cm);
defaultpen(linewidth(0.8bp));
currentprojection = perspective(5, 3, 2);

// 题干与解析：E 在 BD 上，BE = 1，DE = 2；用 3D 坐标表达遮挡关系。
triple E = (0,0,0);
triple B = (-1,0,0);
triple D = (2,0,0);
triple A = (0,0,sqrt(2));
triple C = (2,2*sqrt(3),0);

draw(B--A);
draw(A--D);
draw(A--C);
draw(B--C);
draw(C--D);
draw(B--D,dashed);
draw(A--E,dashed);
draw(E--C,dashed);
draw(E--D,dashed);

dot(A);
dot(B);
dot(C);
dot(D);
dot(E);

label("$A$",A,N);
label("$B$",B,SW);
label("$C$",C,SE);
label("$D$",D,NE);
label("$E$",E,SW);
