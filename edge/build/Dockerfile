FROM almalinux@sha256:e6d31b01fca10ed4f914e84e1139c3a40d6acf3d8346224a32f3e5649b1a3f7d
COPY .work/rpms/ /rpms/
COPY build/rpms.lock.json build/install-rpms.py /rpm-lock/
RUN /usr/libexec/platform-python /rpm-lock/install-rpms.py
COPY .work/sources/ /sources/
COPY deps.lock.json bundled-components.lock.json VERSION /build/
COPY build/build.sh build/fetch.py /build/build/
COPY build/keys/ /build/build/keys/
COPY build/patches/ /build/build/patches/
COPY test/tools/ /build/test/tools/
RUN sh /build/build/build.sh
COPY build/link-runtime.sh build/normalize-archives.py build/licenses.py build/verify-elf.sh build/package.sh /build/build/
RUN sh /build/build/link-runtime.sh && python3 /build/build/normalize-archives.py && python3 /build/build/licenses.py && sh /build/build/verify-elf.sh /opt/cdn-openresty
COPY lua/ /opt/cdn-openresty/lualib/
COPY licenses/ /opt/cdn-openresty/licenses/project/
COPY images.lock.json bundled-components.lock.json /opt/cdn-openresty/
RUN cp /build/deps.lock.json /rpm-lock/rpms.lock.json /build/VERSION /opt/cdn-openresty/
ENTRYPOINT ["sh", "/build/build/package.sh"]
