FROM node:24-alpine
WORKDIR /site
COPY --chown=node:node llms.txt llms-full.txt ./
COPY --chown=node:node web/index.html web/style.css web/preview.mjs web/http.mjs web/serve.mjs web/mark.png web/social.png web/robots.txt web/sitemap.xml ./web/
COPY LICENSE NOTICE /licenses/
LABEL org.opencontainers.image.licenses="Apache-2.0"
ENV HOST=0.0.0.0
USER node
EXPOSE 4173
CMD ["node", "web/serve.mjs"]
