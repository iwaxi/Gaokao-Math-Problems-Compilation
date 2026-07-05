import three;

// 题干与解析给出的关系：BCD 为底面，BC=BD=2，CD=2sqrt(3)；
// A 到 B、C、D 等距，且 AB=AC=AD=2sqrt(2)。
// 取 B=(0,0,0), C=(2,0,0), D=(-1,sqrt(3),0), A=(1,sqrt(3),2)。
currentprojection = orthographic(5,4,2,center=true);
size3(4.6cm,4.4cm,4.8cm);

pen s = linewidth(0.9);
pen h = dashed + linewidth(0.9);

triple A = (1, sqrt(3), 2);
triple B = (0, 0, 0);
triple C = (2, 0, 0);
triple D = (-1, sqrt(3), 0);

draw(A--B, s);
draw(A--C, s);
draw(A--D, s);
draw(B--C, s);
draw(B--D, s);
draw(C--D, h);

label("$A$", A, N);
label("$B$", B, S);
label("$C$", C, E);
label("$D$", D, W);
