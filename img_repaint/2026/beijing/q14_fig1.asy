// original_pdf: source/普通高考/2026/2026北京.pdf
// page: 2
// evidence: pdfimages -all source/普通高考/2026/2026北京.pdf -> tmp/redraw_pdfimages/beijing-002.png (direct embedded figure extraction, complete target figure); mutool show source/普通高考/2026/2026北京.pdf 1 contents -> /Image37 Do at 36 368.34 116.25 111 cm; page render tmp/redraw_pages/2026_beijing-2.png; 100px grid preview tmp/redraw_grid/2026_beijing_p2_grid100.png; final no-grid crop box x1=90,y1=907,x2=382,y2=1185
// elements: tetrahedron A-BCD; base triangle BCD; edges AB, AC, AD, BC, BD; hidden edge CD; no extra diagonals
// relations: A is above the base triangle; D-C is the hidden base edge; B is the lower vertex; C is the right vertex; the base reads as a wide triangle with CD dashed horizontally
// solid segments: A--B, A--C, A--D, B--C, B--D
// dashed segments: C--D
// labels: A above apex; B below and clear of BD; C right; D left; avoid placing any label on the dashed CD
// view semantics: a left-front-top orthographic view with z as height so the tetrahedron reads like the scanned figure and keeps B away from the dashed base edge
import three;

size(5.2cm);
currentprojection = orthographic(0, 0, 1, up=Z, center=true);

triple D = (-1.55, 0.05, 0);
triple B = (-0.10, -1.12, 0);
triple C = (1.55, 0.05, 0);
triple A = (0.00, 2.00, 0);

pen solidpen = linewidth(0.9bp);
pen dashpen = linewidth(0.9bp) + linetype("4 3");

draw(A--B, solidpen);
draw(A--C, solidpen);
draw(A--D, solidpen);
draw(B--C, solidpen);
draw(B--D, solidpen);
draw(D--C, dashpen);

label("$A$", A, dir(90));
label("$B$", B, dir(250));
label("$C$", C, dir(0));
label("$D$", D, dir(180));
