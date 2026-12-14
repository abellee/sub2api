// PBR inlays. The wave propagates from the lock out to the corner armor.
float span = abs(vRelief.x) + .33 * abs(vRelief.y - 1.12);
float field = uCharge * 2.95 - span;
float lit = smoothstep(-.12, .28, field);
float wave = exp(-abs(field) * 7.) * uCharge;
float run = pow(.5 + .5 * cos(span * 8. - uClock * 5.), 5.);
float rim = smoothstep(1.41,1.75,vRelief.y);
float flux = lit * (.34 + .45 * run) + 2.1 * wave;
flux += rim * uUnlock * (1.3 + run * 2.3);
totalEmissiveRadiance += vec3(1.,.34,.039) * flux * uInlay;
