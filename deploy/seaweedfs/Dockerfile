# The storage of the agents' files. Its parts have no password, so they only
# listen inside the container: the network gets just S3 (8333), with the keys
# in AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY, and S3's gRPC (18333), which
# only takes local calls. The image's default command, mini, would open all.
FROM chrislusf/seaweedfs:4.56
# Without both keys S3 would take anyone: it doesn't start.
ENTRYPOINT ["/bin/sh", "-c", "[ -n \"$AWS_ACCESS_KEY_ID\" ] && [ -n \"$AWS_SECRET_ACCESS_KEY\" ] || { echo 'AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY must be set' >&2; exit 1; }; exec /entrypoint.sh \"$@\"", "--"]
CMD ["server", "-ip=127.0.0.1", "-ip.bind=127.0.0.1", "-filer", \
     "-s3", "-s3.ip.bind=0.0.0.0", "-s3.iam=false", "-s3.port.iceberg=0", "-s3.port.lance=0", \
     "-master.volumeSizeLimitMB=64"]
