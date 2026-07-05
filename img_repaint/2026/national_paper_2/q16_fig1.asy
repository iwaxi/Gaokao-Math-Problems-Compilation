// original_pdf: source/普通高考/2026/2026全国2(辽宁,重庆,海南,吉林,黑龙江,山西,云南,广西,甘肃,贵州,新疆,四川,内蒙古,陕西,青海,宁夏,西藏).pdf
// page: 3
// evidence: tmp/national2_pages/page-3.png rendered from the original PDF at 180dpi; q16 crop box x1=86,y1=390,x2=480,y2=646 on the no-grid page image; grid check via tmp/crop_grid/national2_page3_grid100.png with 100px major grid and 50px fine grid; final original-side comparison crop: tmp/redraw_2026_full_rework/national_paper_2/q16_orig_crop.png
// elements: tetrahedron A-BCD; E lies on BD; visible edges AB, AC, AD, BC, CD; hidden/auxiliary segments BD, AE, CE; right-angle marker at E between AE and ED
// relations: AE ⟂ CE, AE ⟂ DE, CD ⟂ AD; B,E,D are collinear; BE and ED are dashed subsegments of BD; C is below the base line, D is to the right, A is above E, B is left of E
// solid segments: AB, AC, AD, BC, CD
// dashed segments: B--E, E--D, A--E, E--C
// labels: A above apex, B left-low, C low-right, D right, E slightly below the dashed base line and clear of the right-angle mark
// view semantics: orthographic view from slightly left/front and above the base plane, with z as vertical so the projected screen reads as the scanned figure
import three;
size(5.5cm);
currentprojection = orthographic(-0.95, -1.85, 1.0, up=Z);

triple E = (0,0,0);
triple B = (-1,0,0);
triple D = (2,0,0);
triple A = (0,0,sqrt(2));
triple C = (2,2*sqrt(3),0);

pen solidpen = linewidth(0.9bp);
pen dashpen = linewidth(0.9bp) + linetype("4 3");

draw(A--B, solidpen);
draw(A--C, solidpen);
draw(A--D, solidpen);
draw(B--C, solidpen);
draw(C--D, solidpen);
draw(B--D, dashpen);
draw(A--E, dashpen);
draw(E--C, dashpen);

dot("$A$", A, dir(110));
dot("$B$", B, dir(200));
dot("$C$", C, dir(-20));
dot("$D$", D, dir(10));
dot("$E$", E, dir(240));
