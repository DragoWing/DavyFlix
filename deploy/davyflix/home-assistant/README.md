# Bioscoopstand met Home Assistant

De lampen dimmen als je op een gekozen scherm iets afspeelt, gaan zacht aan bij pauze en komen terug zoals ze
waren bij de aftiteling van een film of als je stopt.

1. **Blueprint importeren.** Home Assistant → Instellingen → Automatiseringen en scènes → Blueprints → Blueprint
   importeren. Plak het adres van [`bioscoopstand.yaml`](bioscoopstand.yaml) in deze map. Is de repository privé, maak het bestand dan
   zelf aan als `config/blueprints/automation/davyflix/bioscoopstand.yaml`.
2. **Automatisering maken.** Kies de blueprint, je lampen en een lange, willekeurige webhook-ID. Die code is een
   geheim: wie hem kent, kan de lampen bedienen.
3. **DavyFlix koppelen.** Admin → Afspelen → Bioscoopstand. Vul het adres in,
   `http(s)://<jouw Home Assistant>/api/webhook/<webhook-ID>`, en klik op **Lampen testen**.
4. **Schermen kiezen.** Zet alleen de schermen aan die in de kamer van de lampen staan. Andere schermen op de server doen niets.

Goed om te weten:

- De DavyFlix-server moet Home Assistant kunnen bereiken. Staat de server niet thuis, gebruik dan het adres
  waarmee je Home Assistant van buitenaf opent en laat "Alleen vanaf het thuisnetwerk" uit.
- Home Assistant antwoordt ook "gelukt" op een onbekende webhook. Reageren de lampen niet op de test, controleer dan de webhook-ID.
- De aftiteling herkent DavyFlix aan de marker van de film of aflevering. Is die er niet, dan komen de lampen terug als je stopt.
- Is het scherm acht tellen leeg, dan telt dat als stoppen. De volgende aflevering begint daarbinnen, dus de lampen blijven dan gedimd.
