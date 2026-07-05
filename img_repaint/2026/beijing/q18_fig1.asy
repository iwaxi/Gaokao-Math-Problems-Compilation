// original_pdf: source/普通高考/2026/2026北京.pdf
// page: 3
// evidence: pdfimages -all source/普通高考/2026/2026北京.pdf -> tmp/redraw_pdfimages/beijing-003.png (direct embedded figure extraction, complete target figure); mutool show source/普通高考/2026/2026北京.pdf 5 contents -> /Image40 Do at 36 355.09 134.25 105 cm; page render tmp/redraw_pages/2026_beijing-3.png; 100px grid preview tmp/redraw_grid/2026_beijing_p3_grid100.png; final no-grid crop box x1=90,y1=955,x2=426,y2=1218
// elements: triangular prism ABC-A1B1C1; E midpoint of A1B1; D midpoint of AC; P on plane A1B1C1 with EP // B1C1
// relations: B1C1 and BC are the two visible parallel base edges; A and A1 are the hidden corresponding vertices; AB, AC, and AA1 are hidden or auxiliary; E lies on A1B1 and D lies on AC; EP is parallel to B1C1; DE and DP are auxiliary dashed segments
// solid segments: B--B1, B1--A1, A1--C1, C1--C, B1--C1, B--C, E--P
// dashed segments: A--A1, A--B, A--C, E--D, P--D
// labels: B1 left-top, C1 right-top, A1 above the prism apex, B left-bottom, C right-bottom, A centered low and kept clear of the dashed AA1 line, E on A1B1, D on AC, P inside the top face; keep all labels off the dashed auxiliary lines
// view semantics: a front-left orthographic prism view so the top face reads like the scanned figure and the hidden vertex A stays behind the front edge BC
import three;

size(6.0cm);
currentprojection = orthographic(0, 0, 1, up=Z, center=true);

triple B = (0.00, 0.00, 0);
triple C = (5.15, 0.00, 0);
triple A = (2.70, 1.05, 0);
triple B1 = (0.00, 2.70, 0);
triple C1 = (5.15, 2.70, 0);
triple A1 = (2.70, 3.80, 0);
triple E = (1.35, 3.25, 0);
triple D = (3.92, 0.53, 0);
triple P = (3.72, 3.25, 0);

pen solidpen = linewidth(0.9bp);
pen dashpen = linewidth(0.9bp) + linetype("4 3");

draw(A--A1, dashpen);
draw(A--B, dashpen);
draw(A--C, dashpen);
draw(E--D, dashpen);
draw(P--D, dashpen);

draw(B--B1, solidpen);
draw(B1--A1, solidpen);
draw(A1--C1, solidpen);
draw(C1--C, solidpen);
draw(B1--C1, solidpen);
draw(B--C, solidpen);
draw(E--P, solidpen);

label("$A$", A, dir(-90));
label("$B$", B, dir(240));
label("$C$", C, dir(300));
label("$D$", D, dir(-100));
label("$A_1$", A1, dir(90));
label("$B_1$", B1, dir(180));
label("$C_1$", C1, dir(0));
label("$E$", E, dir(140));
label("$P$", P, dir(20));
