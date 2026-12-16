# Scenery comes from open data, not aerial imagery or 3D tiles

The Generated world is built from OpenStreetMap ways around the walker, the data a Generated walk already downloads
and caches. Aerial imagery and photorealistic 3D tiles were rejected: they need an account, key or token and often
billing, their terms restrict caching, and pictures taken from the air look wrong from eye height. Open data keeps
Generated walks free of sign-up, works from the cache, and only asks for attribution. The price is a plain world:
anything we want to see (terrain, trees, buildings) has to be generated from data. Terrain comes from the Terrain Tiles
on AWS Open Data and land cover from OpenStreetMap; ground textures are drawn by our own code.
